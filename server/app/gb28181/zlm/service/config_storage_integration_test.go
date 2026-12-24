package service_test

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	gbconfig "uvplatform.com/uvp-gb28181/app/gb28181/config"
	"uvplatform.com/uvp-gb28181/app/gb28181/zlm"
	"uvplatform.com/uvp-gb28181/app/gb28181/zlm/node"
	"uvplatform.com/uvp-gb28181/app/gb28181/zlm/service"
)

// scripts/test-zlm-storage.py starts a disposable loopback node and checks the
// resulting downloads, JPEG cache and on-disk configuration across a restart.
func TestStoragePathIsolatedNode(t *testing.T) {
	root := os.Getenv("UVP_TEST_STORAGE_TMP")
	if root == "" {
		t.Skip("run scripts/test-zlm-storage.py with a local MediaServer binary")
	}
	port, err := strconv.Atoi(os.Getenv("UVP_TEST_STORAGE_PORT"))
	require.NoError(t, err)
	reg := fakeRegistry(t, node.Node{Name: "isolated", Host: "127.0.0.1", APIPort: port, APISecret: os.Getenv("UVP_TEST_STORAGE_SECRET"), MediaServerUUID: "isolated", State: node.StateActive})
	svc := service.NewConfigService(reg, zlm.NewServiceAdapter(gbconfig.MediaConfig{}))
	id := reg.List()[0].ID
	ctx := context.Background()
	recording := filepath.Join(root, "disk", "new")
	snap := filepath.Join(root, "snap")
	req := service.UpdateConfigReq{Changes: map[string]string{"protocol.mp4_save_path": recording + "/", "api.snapRoot": snap}}
	for key, path := range req.Changes {
		resp, err := svc.Update(ctx, id, service.UpdateConfigReq{CheckPath: &service.StoragePathCheck{Key: key, Path: path}})
		require.NoError(t, err)
		require.NotNil(t, resp.PathPreview)
		require.Equal(t, key == "protocol.mp4_save_path", resp.PathPreview.AddDownloadRoot)
		if resp.PathPreview.AddDownloadRoot {
			req.ConfirmRecordingRoot = resp.PathPreview.Path
		}
	}
	result, err := svc.Update(ctx, id, req)
	require.NoError(t, err)
	require.Equal(t, map[string]string{"protocol.mp4_save_path": recording, "api.snapRoot": snap}, result.Actual)
	require.ElementsMatch(t, []string{"protocol.mp4_save_path", "api.snapRoot"}, result.Applied)
}
