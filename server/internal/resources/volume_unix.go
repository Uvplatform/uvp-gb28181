//go:build !windows

package resources

import (
	"os"
	"strconv"
	"syscall"
)

func volumeID(path string) string {
	fi, err := os.Stat(path)
	if err != nil {
		return ""
	}
	return strconv.FormatUint(uint64(fi.Sys().(*syscall.Stat_t).Dev), 10)
}
