package devicecapture

import (
	"errors"

	"github.com/google/uuid"
	gbconfig "uvplatform.com/uvp-gb28181/app/gb28181/config"
)

func UploadURL(token string) (string, error) {
	parsed, err := uuid.Parse(token)
	if err != nil || parsed.String() != token {
		return "", ErrNotFound
	}
	base := gbconfig.CurrentSnapshotUploadSettings().EffectiveAddress
	if base == "" {
		return "", errors.New("抓拍上传地址未配置，请在国标服务配置中设置")
	}
	return base + "/api/gb28181/device-snapshots/uploads/" + token + "/", nil
}
