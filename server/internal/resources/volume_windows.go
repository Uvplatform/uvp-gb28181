package resources

import (
	"path/filepath"
	"strings"
)

func volumeID(path string) string { return strings.ToUpper(filepath.VolumeName(path)) }
