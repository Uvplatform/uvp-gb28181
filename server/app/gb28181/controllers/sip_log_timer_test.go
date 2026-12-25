package controllers

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	gbconfig "uvplatform.com/uvp-gb28181/app/gb28181/config"
	"uvplatform.com/uvp-gb28181/app/global/app"
	"uvplatform.com/uvp-gb28181/app/utils/ymlconfig"
)

func TestSIPLogServiceConfigWindow(t *testing.T) {
	previous := app.ConfigYml
	cfg := &serviceConfigTestYAML{values: map[string]interface{}{gbconfig.SIPTraceRetentionDaysConfigKey: 7}}
	app.ConfigYml = cfg
	sc := NewServiceConfigController()
	t.Cleanup(func() { sc.StopSIPLogTimer(); app.ConfigYml = previous })
	sc.StartSIPLogTimer(func() error { t.Error("early expiry"); return nil })
	active := false
	sc.SetSIPTraceSwitcher(func(enabled bool) error { active = enabled; return nil })
	sc.SetSIPTraceRuntimeProvider(func() bool { return active })
	router := newServiceConfigRouter(sc)
	put := func(sip any, status int) SIPLogUpdateResult {
		t.Helper()
		data, err := json.Marshal(sc.currentServiceConfig())
		require.NoError(t, err)
		var payload map[string]any
		require.NoError(t, json.Unmarshal(data, &payload))
		delete(payload, "sipLog")
		if sip != nil {
			payload["sipLog"] = sip
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, httptest.NewRequest(http.MethodPut, "/service-config", jsonBody(t, payload)))
		require.Equal(t, status, res.Code, res.Body.String())
		var result struct {
			Data ServiceConfig `json:"data"`
		}
		if status == 200 {
			require.NoError(t, json.Unmarshal(res.Body.Bytes(), &result))
		}
		return result.Data.SIPLog
	}
	for _, v := range []any{0, -1, 1.5, 1441} {
		put(map[string]any{"enabled": true, "autoCloseMinutes": v}, 400)
	}
	require.Zero(t, cfg.saveNum)
	start := time.Now()
	enabled := put(map[string]any{"enabled": true}, 200)
	require.True(t, enabled.Applied && active)
	require.Equal(t, 30, *enabled.AutoCloseMinutes)
	at, err := time.Parse(time.RFC3339Nano, enabled.ExpiresAt)
	require.NoError(t, err)
	require.WithinDuration(t, start.Add(30*time.Minute), at, time.Second)
	require.Equal(t, enabled.ExpiresAt, put(nil, 200).ExpiresAt)
	require.Equal(t, enabled.ExpiresAt, put(enabled, 200).ExpiresAt)
	custom := put(map[string]any{"enabled": true, "autoCloseMinutes": 45}, 200)
	require.NotEqual(t, enabled.ExpiresAt, custom.ExpiresAt)
	require.Equal(t, 45, *custom.AutoCloseMinutes)
	sc.expireSIPLog(enabled.ExpiresAt)
	require.True(t, gbconfig.SIPTraceEnabled())
	cfg.saveErr = errors.New("disk full")
	put(map[string]any{"enabled": false}, 500)
	require.Equal(t, custom.ExpiresAt, currentSIPLog().ExpiresAt)
	require.NotNil(t, sc.sipLogTimer)
	cfg.saveErr = nil
	off := put(map[string]any{"enabled": false}, 200)
	require.Empty(t, off.ExpiresAt)
	require.False(t, active)
	require.Nil(t, sc.sipLogTimer)
	put(custom, 400)
	require.False(t, gbconfig.SIPTraceEnabled())
	require.Equal(t, 7, cfg.GetInt(gbconfig.SIPTraceRetentionDaysConfigKey))
}

func TestSIPLogRestoreDeadlineAndExpire(t *testing.T) {
	previous := app.ConfigYml
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "config.yml"), []byte("gb28181:\n  trace:\n    enabled: true\n"), 0600))
	app.ConfigYml = ymlconfig.CreateYamlFactory(dir)
	sc := NewServiceConfigController()
	t.Cleanup(func() { sc.StopSIPLogTimer(); app.ConfigYml = previous })
	stopped := make(chan struct{}, 1)
	stop := func() error { stopped <- struct{}{}; return nil }
	sc.StartSIPLogTimer(stop)
	legacy := currentSIPLog()
	at, err := time.Parse(time.RFC3339Nano, legacy.ExpiresAt)
	require.NoError(t, err)
	require.WithinDuration(t, time.Now().Add(30*time.Minute), at, time.Second)
	sc.StopSIPLogTimer()
	app.ConfigYml = ymlconfig.CreateYamlFactory(dir)
	require.Equal(t, legacy.ExpiresAt, currentSIPLog().ExpiresAt)
	app.ConfigYml.Set(gbconfig.SIPTraceExpiresAtConfigKey, time.Now().Add(150*time.Millisecond).UTC().Format(time.RFC3339Nano))
	require.NoError(t, app.ConfigYml.SaveConfig())
	sc.StartSIPLogTimer(stop)
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("capture did not stop")
	}
	require.False(t, gbconfig.SIPTraceEnabled())
	require.False(t, ymlconfig.CreateYamlFactory(dir).GetBool(gbconfig.SIPTraceEnabledConfigKey))
}

func TestSIPLogExpiredOnBootStopsEvenIfSaveFails(t *testing.T) {
	previous := app.ConfigYml
	app.ConfigYml = &serviceConfigTestYAML{values: map[string]interface{}{
		gbconfig.SIPTraceEnabledConfigKey:   true,
		gbconfig.SIPTraceExpiresAtConfigKey: time.Now().Add(-time.Minute).Format(time.RFC3339Nano),
	}, saveErr: errors.New("disk full")}
	sc := NewServiceConfigController()
	t.Cleanup(func() { sc.StopSIPLogTimer(); app.ConfigYml = previous })
	require.False(t, gbconfig.SIPTraceEnabled())
	stopped := make(chan struct{})
	sc.StartSIPLogTimer(func() error { close(stopped); return nil })
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("expired capture survived restart")
	}
	require.False(t, currentSIPLog().Enabled)
}
