package devicesessions

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"uvplatform.com/uvp-gb28181/app/deviceaccess"
)

func TestRequestUploadURLUsesConfiguredAddressAndValidatesToken(t *testing.T) {
	t.Setenv("UVP_SNAPSHOT_UPLOAD_BASE_URL", "http://camera.example:5177")
	token := uuid.NewString()
	ctx := deviceaccess.WithBaseURL(context.Background(), "https://console.example")
	got, err := RequestUploadURL(ctx, token)
	require.NoError(t, err)
	require.Equal(t, "http://camera.example:5177/api/gb28181/device-snapshots/uploads/"+token+"/", got)
	_, err = RequestUploadURL(context.Background(), token)
	require.NoError(t, err)
	_, err = RequestUploadURL(ctx, "../../other")
	require.Error(t, err)
	for _, base := range []string{"", "http://localhost:8280", "http://[::1]:8280", "http://0.0.0.0:8280", "https://user:pass@example.com", "https://example.com?x=y"} {
		t.Setenv("UVP_SNAPSHOT_UPLOAD_BASE_URL", base)
		_, err = RequestUploadURL(ctx, token)
		require.Error(t, err)
	}
}

func TestCreateCaptureBuildsCommandFromConfiguredUploadAddress(t *testing.T) {
	t.Setenv("UVP_SNAPSHOT_UPLOAD_BASE_URL", "http://camera.example:15500")
	service, commands, _, _, _ := newCaptureTestService(t)
	service.uploadURL = RequestUploadURL
	require.True(t, service.Ready())
	ctx := deviceaccess.WithBaseURL(context.Background(), "https://console.example")
	_, err := service.CreateCapture(ctx, CaptureRequest{ClientID: 91, Scope: captureScope(), DeviceID: captureTestDevice, ChannelID: captureTestChannel, IdempotencyKey: "ingress-capture", SnapNum: 1, Interval: 1})
	require.NoError(t, err)
	require.Len(t, commands.commands, 1)
	body, err := commands.commands[0].Build(1)
	require.NoError(t, err)
	require.Contains(t, string(body), "http://camera.example:15500/api/gb28181/device-snapshots/uploads/")
}
