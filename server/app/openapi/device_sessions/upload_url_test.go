package devicesessions

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"uvplatform.com/uvp-gb28181/app/deviceaccess"
	"uvplatform.com/uvp-gb28181/app/gb28181/setup"
)

func TestRequestUploadURLUsesConfiguredAddressAndValidatesToken(t *testing.T) {
	t.Setenv("UVP_SNAPSHOT_UPLOAD_BASE_URL", "http://camera.example:5177")
	token := uuid.NewString()
	uploadURL := RequestUploadURL(nil)
	ctx := deviceaccess.WithBaseURL(context.Background(), "https://console.example")
	got, err := uploadURL(ctx, token)
	require.NoError(t, err)
	require.Equal(t, "http://camera.example:5177/api/gb28181/device-snapshots/uploads/"+token+"/", got)
	_, err = uploadURL(context.Background(), token)
	require.NoError(t, err)
	_, err = uploadURL(ctx, "../../other")
	require.Error(t, err)
	for _, base := range []string{"", "http://localhost:8280", "http://[::1]:8280", "http://0.0.0.0:8280", "https://user:pass@example.com", "https://example.com?x=y"} {
		t.Setenv("UVP_SNAPSHOT_UPLOAD_BASE_URL", base)
		_, err = uploadURL(ctx, token)
		require.Error(t, err)
	}
}

func TestCreateCaptureBuildsCommandFromConfiguredUploadAddress(t *testing.T) {
	t.Setenv("UVP_SNAPSHOT_UPLOAD_BASE_URL", "")
	t.Setenv("UVP_SNAPSHOT_UPLOAD_PUBLIC_HTTP_PORT", "51065")
	service, commands, _, db, _ := newCaptureTestService(t)
	require.NoError(t, db.AutoMigrate(&setup.SIPConfig{}))
	require.NoError(t, db.Create(&setup.SIPConfig{
		ID: setup.SingletonID, DeploymentMode: setup.DeploymentPublic, AdvertiseIP: "62.234.152.39",
	}).Error)
	service.uploadURL = RequestUploadURL(db)
	require.True(t, service.Ready())
	ctx := deviceaccess.WithBaseURL(context.Background(), "https://console.example")
	_, err := service.CreateCapture(ctx, CaptureRequest{ClientID: 91, Scope: captureScope(), DeviceID: captureTestDevice, ChannelID: captureTestChannel, IdempotencyKey: "ingress-capture", SnapNum: 1, Interval: 1})
	require.NoError(t, err)
	require.Len(t, commands.commands, 1)
	body, err := commands.commands[0].Build(1)
	require.NoError(t, err)
	require.Contains(t, string(body), "http://62.234.152.39:51065/api/gb28181/device-snapshots/uploads/")
}
