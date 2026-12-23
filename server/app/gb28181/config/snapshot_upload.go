package config

import (
	"errors"
	"os"
	"strings"

	"uvplatform.com/uvp-gb28181/app/deviceaccess"
	"uvplatform.com/uvp-gb28181/app/global/app"
)

const SnapshotUploadAddressKey = "gb28181.snapshot_upload.address"

type SnapshotUploadSettings struct {
	Address          string `json:"address"`
	EffectiveAddress string `json:"effectiveAddress,omitempty"`
}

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

func CurrentSnapshotUploadSettings() SnapshotUploadSettings {
	var settings SnapshotUploadSettings
	if app.ConfigYml != nil {
		settings.Address = strings.TrimSpace(app.ConfigYml.GetString(SnapshotUploadAddressKey))
	}
	address := settings.Address
	if address == "" {
		address = os.Getenv("UVP_SNAPSHOT_UPLOAD_BASE_URL")
	}
	settings.EffectiveAddress, _ = SnapshotUploadAddress(address)
	return settings
}
