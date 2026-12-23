package config

import (
	"testing"

	"github.com/stretchr/testify/require"
	"uvplatform.com/uvp-gb28181/app/gb28181/setup"
)

func TestAutomaticSnapshotUploadAddress(t *testing.T) {
	for _, tc := range []struct {
		name                         string
		mode                         setup.DeploymentMode
		advertisedIP, endpoint, port string
		want, wantError              string
	}{
		{name: "public mapping", mode: setup.DeploymentPublic, advertisedIP: "62.234.152.39", port: "51065", want: "http://62.234.152.39:51065"},
		{name: "published domain takes precedence", mode: setup.DeploymentPublic, advertisedIP: "62.234.152.39", endpoint: "https://capture.example.com:8443/", port: "51065", want: "https://capture.example.com:8443"},
		{name: "VPN endpoint in LAN deployment", mode: setup.DeploymentLAN, endpoint: "http://10.8.0.1:51065", want: "http://10.8.0.1:51065"},
		{name: "public mode refuses VPN endpoint", mode: setup.DeploymentPublic, endpoint: "http://10.8.0.1:51065", wantError: "自动抓拍地址是内网 IP"},
		{name: "no implicit upload port", mode: setup.DeploymentPublic, advertisedIP: "62.234.152.39", wantError: "未配置公网收图入口"},
		{name: "reject carrier NAT", mode: setup.DeploymentPublic, advertisedIP: "100.64.10.1", port: "51065", wantError: "缺少有效公网 IP"},
		{name: "reject bad port", mode: setup.DeploymentPublic, advertisedIP: "62.234.152.39", port: "65536", wantError: "端口无效"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := automaticSnapshotUploadAddress(tc.mode, tc.advertisedIP, tc.endpoint, tc.port)
			require.Equal(t, tc.want, got)
			if tc.wantError != "" {
				require.ErrorContains(t, err, tc.wantError)
			} else {
				require.NoError(t, err)
			}
		})
	}
}
