package devicesessions

import (
	"context"

	"gorm.io/gorm"
	"uvplatform.com/uvp-gb28181/app/gb28181/devicecapture"
)

func RequestUploadURL(db *gorm.DB) func(context.Context, string) (string, error) {
	return func(ctx context.Context, token string) (string, error) {
		return devicecapture.UploadURL(ctx, db, token)
	}
}
