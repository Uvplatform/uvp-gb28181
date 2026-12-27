package resources

import (
	"context"
	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/stretchr/testify/require"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestResourceHistory(t *testing.T) {
	var m Monitor
	for i := int64(0); i < 120; i++ {
		m.publish(&Sample{At: 1000 + i*3000, Scope: "host", Networks: map[string]Rate{"docker0": {In: 1}, "eth1": {Out: float64(i)}}, Volumes: []Volume{{Mount: "/video", Recording: true}, {Mount: "/"}}, IO: map[string]Rate{"/": {In: float64(i)}}})
	}
	view := m.View("unknown", "/missing")
	require.Len(t, view.History, 101)
	require.Equal(t, "eth1", view.Network)
	require.Equal(t, "/video", view.Mount)
	require.Equal(t, 19.0, view.History[0].Net.Out)
	require.Nil(t, view.History[0].Disk)
	require.Equal(t, 119.0, m.View("docker0", "/").History[100].Disk.In)
	m.publish(view.Current)
	require.Len(t, m.View("", "").History, 101)
	m.publish(&Sample{At: view.Current.At + 1, Scope: "container"})
	require.Len(t, m.View("", "").History, 1)
	m.publish(&Sample{At: view.Current.At + 310000, Scope: "container"})
	require.Len(t, m.View("", "").History, 1)
}

func TestResourceDeltas(t *testing.T) {
	v, ok := utilization(cpu.TimesStat{User: 6, Idle: 7, Iowait: 2, Guest: 2}, cpu.TimesStat{User: 3, Idle: 1, Iowait: 1})
	require.True(t, ok)
	require.InDelta(t, 30, v, .01)
	r, ok := rate(counters{20, 40}, counters{5, 10}, 3)
	require.True(t, ok)
	require.Equal(t, Rate{5, 10}, r)
	_, ok = rate(counters{1, 8}, counters{5, 7}, 3)
	require.False(t, ok)
}

func TestResourceContainerCounters(t *testing.T) {
	for _, fixture := range []map[string]string{
		{"cpu.stat": "usage_usec 123\nuser_usec 10", "memory.current": "111"},
		{"cpuacct/cpuacct.usage": "123000", "memory/memory.usage_in_bytes": "111"},
	} {
		usage, memory := containerUsage(func(path string) ([]byte, error) {
			return []byte(fixture[strings.TrimPrefix(path, "/sys/fs/cgroup/")]), nil
		})
		require.Equal(t, uint64(123000), *usage)
		require.Equal(t, uint64(111), *memory)
	}
	usage, memory := containerUsage(func(string) ([]byte, error) { return nil, os.ErrPermission })
	require.Nil(t, usage)
	require.Nil(t, memory)
}

func TestResourceRecordingPath(t *testing.T) {
	require.Equal(t, filepath.FromSlash("vendor/zlm/www"), recordingDir(strings.NewReader("[api]\nmp4_save_path=/skip\n[protocol]\nmp4_save_path=./www"), "vendor/zlm"))
	recording := filepath.Join(t.TempDir(), "video")
	require.Equal(t, recording, recordingDir(strings.NewReader("[protocol]\nmp4_save_path = "+recording), "vendor/zlm"))
}

func TestResourceLiveSampling(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var m Monitor
	done := make(chan struct{})
	go func() { defer close(done); m.Run(ctx, Source{}) }()
	require.Eventually(t, func() bool { v := m.Current(); return v != nil && v.CPU != nil && v.Memory != nil }, 8*time.Second, 100*time.Millisecond)
	v := m.Current()
	require.GreaterOrEqual(t, *v.CPU, 0.0)
	require.LessOrEqual(t, *v.CPU, 100.0)
	require.Greater(t, v.Total, uint64(0))
	t.Logf("live CPU %.2f%%, %d cores, RAM %d/%d, %d filesystems, %d interfaces", *v.CPU, len(v.Cores), *v.Memory, v.Total, len(v.Volumes), len(v.Networks))
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("monitor did not stop")
	}
}

func TestResourceProbeIsolation(t *testing.T) {
	require.Nil(t, probe(func() *Sample { panic("truncated os counter") }))
}
