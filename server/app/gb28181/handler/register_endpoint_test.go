package handler_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	gbmodels "uvplatform.com/uvp-gb28181/app/gb28181/models"
	sec "uvplatform.com/uvp-gb28181/app/gb28181/security"
	gbsip "uvplatform.com/uvp-gb28181/app/gb28181/sip"
	"uvplatform.com/uvp-gb28181/app/global/app"
)

func TestRegisterExplicitLogoutRevokesTrustUntilNextRegistration(t *testing.T) {
	setupEnv(t)
	const did = "34020000001320000095"
	rt := sec.NewRuntime(sec.DefaultPolicy(), nil, sec.NewUnsupportedFirewallClient(), nil)
	s, err := gbsip.NewServer(testCfg(), gbsip.WithSecurityRuntime(rt))
	require.NoError(t, err)
	require.NoError(t, s.Start())
	defer s.Shutdown(context.Background())
	time.Sleep(300 * time.Millisecond)
	require.Equal(t, 200, doRegister(t, did, testPassword, 3600))
	_, before := rt.TrustedEndpoint(did)
	require.True(t, before)
	require.Equal(t, 200, doRegister(t, did, testPassword, 0))
	d, err := gbmodels.FindByDeviceID(t.Context(), did)
	require.NoError(t, err)
	require.Equal(t, gbmodels.DeviceStatusOffline, d.Status)
	_, after := rt.TrustedEndpoint(did)
	rows, err := sec.NewGormStore(app.GormDbSqlite).LoadAuthenticatedEndpoints(t.Context())
	require.NoError(t, err)
	restored := false
	for _, row := range rows {
		if row.DeviceID == did && row.ExpiresAt.After(time.Now()) {
			restored = true
		}
	}

	require.False(t, after)
	require.False(t, restored)
	require.Nil(t, d.RegisterExpireAt)
	require.Equal(t, 200, doRegister(t, did, testPassword, 3600))
	_, trusted := rt.TrustedEndpoint(did)
	require.True(t, trusted)
}
