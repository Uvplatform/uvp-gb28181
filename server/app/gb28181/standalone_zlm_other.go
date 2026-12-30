//go:build !windows

package gb28181

import (
	"context"
	"errors"
)

func restartWindowsZLM(context.Context, string) error {
	return errors.New("Windows 便携包控制命令不可用")
}
