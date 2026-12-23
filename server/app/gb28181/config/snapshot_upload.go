package config

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"

	"gorm.io/gorm"
	"gorm.io/plugin/dbresolver"

	"uvplatform.com/uvp-gb28181/app/deviceaccess"
	"uvplatform.com/uvp-gb28181/app/gb28181/setup"
	"uvplatform.com/uvp-gb28181/app/global/app"
)

const SnapshotUploadAddressKey = "gb28181.snapshot_upload.address"

type SnapshotUploadSettings struct {
	Address          string `json:"address"`
	EffectiveAddress string `json:"effectiveAddress,omitempty"`
	AutomaticAddress string `json:"automaticAddress,omitempty"`
	AutomaticError   string `json:"automaticError,omitempty"`
}

var sharedIPv4Space = netip.MustParsePrefix("100.64.0.0/10")

func SnapshotUploadAddress(address string) (string, error) {
	address = strings.TrimSpace(address)
	if address == "" {
		return "", nil
	}
	base, err := deviceaccess.Validate(address)
	if err != nil {
		return "", errors.New("抓拍上传地址只允许 HTTP 或 HTTPS 的协议、主机和端口")
	}
	return base, nil
}

func CurrentSnapshotUploadSettings(ctx context.Context, db *gorm.DB) SnapshotUploadSettings {
	var settings SnapshotUploadSettings
	var sip setup.SIPConfig
	endpoint := os.Getenv("UVP_SNAPSHOT_UPLOAD_BASE_URL")
	publicPort := os.Getenv("UVP_SNAPSHOT_UPLOAD_PUBLIC_HTTP_PORT")
	if app.ConfigYml != nil {
		settings.Address = strings.TrimSpace(app.ConfigYml.GetString(SnapshotUploadAddressKey))
		if strings.TrimSpace(endpoint) == "" {
			endpoint = app.ConfigYml.GetString("gb28181.snapshot_upload.automatic_base_url")
		}
		if strings.TrimSpace(publicPort) == "" {
			publicPort = app.ConfigYml.GetString("gb28181.snapshot_upload.public_http_port")
		}
	}
	if db != nil {
		result := db.WithContext(ctx).Clauses(dbresolver.Write).Select("deployment_mode", "advertise_ip").
			Where("id = ?", setup.SingletonID).Find(&sip)
		if result.Error != nil {
			settings.AutomaticError = "无法读取国标部署方式，请检查 SIP 配置"
		}
	}
	if settings.AutomaticError == "" {
		automatic, err := automaticSnapshotUploadAddress(sip.DeploymentMode, sip.AdvertiseIP, endpoint, publicPort)
		settings.AutomaticAddress = automatic
		if err != nil {
			settings.AutomaticError = err.Error()
		}
	}
	if settings.Address == "" {
		settings.EffectiveAddress = settings.AutomaticAddress
	} else {
		settings.EffectiveAddress, _ = SnapshotUploadAddress(settings.Address)
	}
	return settings
}

func automaticSnapshotUploadAddress(mode setup.DeploymentMode, advertisedIP, endpoint, publicHTTPPort string) (string, error) {
	if strings.TrimSpace(endpoint) != "" {
		base, err := SnapshotUploadAddress(endpoint)
		if err != nil {
			return "", err
		}
		if mode == setup.DeploymentPublic {
			parsed, err := url.Parse(base)
			if err != nil {
				return "", err
			}
			if ip, err := netip.ParseAddr(parsed.Hostname()); err == nil && !snapshotPublicIP(ip) {
				return "", errors.New("自动抓拍地址是内网 IP，请配置公网收图入口；专网设备可使用手动模式")
			}
		}
		return base, nil
	}
	if mode != setup.DeploymentPublic {
		return "", errors.New("部署尚未配置自动抓拍上传入口")
	}
	// The SIP IP supplies the host only. The public port must come from the
	// dedicated HTTP listener or its external forwarding rule.
	publicHTTPPort = strings.TrimSpace(publicHTTPPort)
	if publicHTTPPort == "" {
		return "", errors.New("未配置公网收图入口，自动模式无法确定设备可访问的端口")
	}
	port, err := strconv.Atoi(publicHTTPPort)
	if err != nil || port < 1 || port > 65535 {
		return "", errors.New("部署配置的公网收图端口无效")
	}
	ip, err := netip.ParseAddr(strings.TrimSpace(advertisedIP))
	if err != nil || !snapshotPublicIP(ip) {
		return "", errors.New("国标对外地址缺少有效公网 IP，请配置公网收图地址")
	}
	return "http://" + net.JoinHostPort(ip.String(), strconv.Itoa(port)), nil
}

func snapshotPublicIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsGlobalUnicast() && !ip.IsPrivate() && !sharedIPv4Space.Contains(ip)
}
