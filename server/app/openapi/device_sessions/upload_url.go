package devicesessions

import (
	"context"

	"uvplatform.com/uvp-gb28181/app/gb28181/devicecapture"
)

func RequestUploadURL(_ context.Context, token string) (string, error) {
	return devicecapture.UploadURL(token)
}
