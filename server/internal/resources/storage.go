package resources

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/shirou/gopsutil/v4/disk"
)

func recordingDir(ini io.Reader, base string) string {
	scan := bufio.NewScanner(ini)
	protocol := false
	for scan.Scan() {
		line := strings.TrimSpace(scan.Text())
		if strings.HasPrefix(line, "[") {
			protocol = line == "[protocol]"
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if protocol && ok && strings.TrimSpace(key) == "mp4_save_path" {
			value = strings.TrimSpace(value)
			if value == "" {
				return ""
			}
			if filepath.IsAbs(value) {
				return filepath.Clean(value)
			}
			return filepath.Join(base, value)
		}
	}
	return ""
}

func (s Source) recording() string {
	if s.ComposeRoot != "" {
		return filepath.Join(s.ComposeRoot, "data", "zlm-www")
	}
	if s.Container {
		return ""
	}
	root := os.Getenv("UVP_STANDALONE_ROOT")
	base := filepath.Join(root, "vendor", "zlm")
	active := filepath.Join(root, "current", "vendor", "zlm")
	if _, err := os.Stat(active); err == nil {
		base = active
	}
	if f, err := os.Open(filepath.Join(root, "config", "zlm.ini")); err == nil {
		defer func() { _ = f.Close() }()
		if path := recordingDir(io.LimitReader(f, 2<<20), base); path != "" {
			return path
		}
	}
	return filepath.Join(base, "www")
}

func (s Source) volumes() []Volume {
	var parts []disk.PartitionStat
	if s.Container {
		for _, path := range []string{"/app/data", "/app/resource/logs", "/app/resource/public/uploads", "/app/resource/public/gb-channel-snapshot"} {
			parts = append(parts, disk.PartitionStat{Mountpoint: path})
		}
	} else {
		parts, _ = disk.Partitions(false)
	}
	var recordingID string
	if rec := s.recording(); rec != "" {
		recordingID = volumeID(rec)
	}
	var out []Volume
	seen := map[string]bool{}
	for _, part := range parts {
		path := part.Mountpoint
		if path == "" || len(out) >= 64 || strings.HasPrefix(path, "/var/lib/docker/") || strings.HasPrefix(path, "/snap/") {
			continue
		}
		switch part.Fstype {
		case "squashfs", "tmpfs", "devtmpfs", "overlay", "proc", "sysfs", "autofs", "nfs", "nfs4", "cifs":
			continue
		}
		id := volumeID(path)
		if id == "" || seen[id] {
			continue
		}
		u, err := disk.Usage(path)
		if err != nil || u.Total == 0 {
			continue
		}
		seen[id] = true
		dev := part.Device
		if runtime.GOOS == "windows" {
			dev = filepath.VolumeName(path)
		} else {
			if resolved, err := filepath.EvalSymlinks(dev); err == nil {
				dev = resolved
			}
			dev = filepath.Base(dev)
		}
		out = append(out, Volume{Mount: path, Total: u.Total, Free: u.Free, device: dev, Recording: id == recordingID})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Recording != out[j].Recording {
			return out[i].Recording
		}
		return float64(out[i].Free)/float64(out[i].Total) < float64(out[j].Free)/float64(out[j].Total)
	})
	return out
}
