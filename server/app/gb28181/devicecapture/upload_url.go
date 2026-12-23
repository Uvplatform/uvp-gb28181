package devicecapture

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"gorm.io/gorm"
	gbconfig "uvplatform.com/uvp-gb28181/app/gb28181/config"
)

func UploadURL(ctx context.Context, db *gorm.DB, token string) (string, error) {
	parsed, err := uuid.Parse(token)
	if err != nil || parsed.String() != token {
		return "", ErrNotFound
	}
	settings := gbconfig.CurrentSnapshotUploadSettings(ctx, db)
	base := settings.EffectiveAddress
	if base == "" {
		if settings.Address == "" && settings.AutomaticError != "" {
			return "", errors.New(settings.AutomaticError)
		}
		return "", errors.New("抓拍上传地址未配置，请在国标服务配置中设置")
	}
	return base + "/api/gb28181/device-snapshots/uploads/" + token + "/", nil
}
