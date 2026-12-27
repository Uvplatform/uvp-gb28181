package resources

import (
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/shirou/gopsutil/v4/process"
)

// Several installations may run on one host. Only attribute MediaServer when
// its actual www mount is this registration's bind mount.
type mediaProcess struct {
	pid         int32
	checked, at time.Time
	seconds     float64
}

func matchesMedia(pid int32, volume os.FileInfo) bool {
	dir := filepath.Join("/proc", strconv.Itoa(int(pid)))
	if exe, err := os.Readlink(filepath.Join(dir, "exe")); err != nil || exe != "/opt/zlm/MediaServer" {
		return false
	}
	mounted, err := os.Stat(filepath.Join(dir, "root/opt/zlm/www"))
	return err == nil && os.SameFile(mounted, volume)
}
func (p *mediaProcess) sample(root string, now time.Time) *MediaUsage {
	vol, err := os.Stat(filepath.Join(root, "data", "zlm-www"))
	if err != nil {
		return nil
	}
	if p.pid == 0 || !matchesMedia(p.pid, vol) {
		p.pid = 0
		if now.Sub(p.checked) < 30*time.Second {
			return nil
		}
		p.checked = now
		p.at = time.Time{}
		ids, _ := process.Pids()
		for _, id := range ids {
			if matchesMedia(id, vol) {
				p.pid = id
				break
			}
		}
		if p.pid == 0 {
			return nil
		}
	}
	proc, err := process.NewProcess(p.pid)
	if err != nil {
		return nil
	}
	t, err := proc.Times()
	if err != nil {
		return nil
	}
	mem, err := proc.MemoryInfo()
	if err != nil {
		return nil
	}
	seconds := t.User + t.System
	prev, at := p.seconds, p.at
	p.seconds, p.at = seconds, now
	if at.IsZero() || seconds < prev || !now.After(at) {
		return nil
	}
	return &MediaUsage{CPU: (seconds - prev) / now.Sub(at).Seconds(), RSS: mem.RSS}
}
