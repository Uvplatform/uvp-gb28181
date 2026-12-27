package controllers

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"uvplatform.com/uvp-gb28181/app/global/app"
	"uvplatform.com/uvp-gb28181/app/utils/response"
	"uvplatform.com/uvp-gb28181/internal/resources"
)

func TestResourceAPIComposeFallback(t *testing.T) {
	oldConfig, oldResponse, oldLog := app.ConfigYml, app.Response, app.ZapLog
	app.ConfigYml = &configControllerYML{values: map[string]interface{}{"upgrade.deployment": "compose"}}
	app.Response, app.ZapLog = response.NewResponseHandler(), zap.NewNop()
	t.Cleanup(func() { app.ConfigYml, app.Response, app.ZapLog = oldConfig, oldResponse, oldLog })
	t.Setenv("UVP_UPDATER_SOCKET", t.TempDir()+"/missing.sock")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); RunResourceMonitor(ctx) }()
	defer func() { cancel(); <-done; resourceMonitor = resources.Monitor{} }()
	require.Eventually(t, func() bool { return resourceMonitor.Current() != nil }, 3*time.Second, 20*time.Millisecond)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/api/system/resources?mount=/untrusted&network=missing", nil)
	(&ServiceUpgradeController{}).Resources(c)
	require.Equal(t, 200, w.Code)
	require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	var result struct {
		Data resources.View `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &result))
	require.NotNil(t, result.Data.Current)
	require.Equal(t, "container", result.Data.Current.Scope)
	require.Zero(t, result.Data.Current.Total)
	require.NotContains(t, w.Body.String(), "untrusted")
	require.NotContains(t, w.Body.String(), "missing.sock")
}
