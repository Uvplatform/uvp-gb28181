package app

import (
	"context"
	"go.uber.org/zap"
	"gorm.io/gorm"
	"uvplatform.com/uvp-gb28181/app/utils/logging"
)

func Log(ctx context.Context) *zap.Logger { return logging.FromContext(ctx, ZapLog) }

// BackgroundLog returns the process logger for work that has no request
// context (timers, background workers). Request handlers must keep using
// Log(ctx) so entries carry request fields.
func BackgroundLog() *zap.Logger { return ZapLog }

func DBContext(ctx context.Context, dialect ...string) *gorm.DB {
	if ctx == nil {
		ctx = context.Background()
	}
	return DB(dialect...).WithContext(ctx)
}
