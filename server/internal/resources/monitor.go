// Package resources samples local counters outside HTTP and updater request paths.
// Published snapshots are immutable and shared by all viewers.
package resources

import (
	"context"
	"math"
	"net"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/mem"
	gnet "github.com/shirou/gopsutil/v4/net"
)

const Interval = 3 * time.Second
const window = 5 * time.Minute

type Rate struct {
	In  float64 `json:"in"` // bytes received or read per second
	Out float64 `json:"out"`
}
type Volume struct {
	Mount     string `json:"mount"`
	Total     uint64 `json:"total"`
	Free      uint64 `json:"free"`
	Recording bool   `json:"recording"`
	device    string
}
type Sample struct {
	At       int64           `json:"at"`
	Scope    string          `json:"scope"` // host, docker-host, container
	CPU      *float64        `json:"cpu"`   // cores for containers, percent otherwise
	Cores    []float64       `json:"cores,omitempty"`
	Memory   *uint64         `json:"memory"`
	Total    uint64          `json:"total,omitempty"`
	Cached   uint64          `json:"cached,omitempty"`
	Networks map[string]Rate `json:"networks"`
	Volumes  []Volume        `json:"volumes"`
	IO       map[string]Rate `json:"io"`
	Media    *MediaUsage     `json:"media,omitempty"`
}
type MediaUsage struct {
	CPU float64 `json:"cpu"` // logical cores
	RSS uint64  `json:"rss"`
}
type Point struct {
	At     int64    `json:"at"`
	CPU    *float64 `json:"cpu"`
	Memory *uint64  `json:"memory"`
	Net    *Rate    `json:"net"`
	Disk   *Rate    `json:"disk"`
}
type View struct {
	Current *Sample `json:"current"`
	History []Point `json:"history"`
	Network string  `json:"network"`
	Mount   string  `json:"mount"`
}
type Monitor struct {
	mu      sync.RWMutex
	samples []*Sample
}

func (m *Monitor) publish(s *Sample) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if n := len(m.samples); n > 0 {
		last := m.samples[n-1]
		if last.Scope != s.Scope || last.At > s.At {
			m.samples = nil
		} else if last.At == s.At {
			return
		}
	}
	for len(m.samples) > 0 && (len(m.samples) >= int(window/Interval)+1 || s.At-m.samples[0].At > window.Milliseconds()) {
		m.samples[0] = nil
		m.samples = m.samples[1:]
	}
	m.samples = append(m.samples, s)
}

func (m *Monitor) Current() *Sample {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if len(m.samples) == 0 {
		return nil
	}
	return m.samples[len(m.samples)-1]
}

func (m *Monitor) View(network, mount string) View {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if len(m.samples) == 0 {
		return View{}
	}
	s := m.samples[len(m.samples)-1]
	if _, ok := s.Networks[network]; !ok {
		network = ""
		// Keep the default stable. Prefer a physical NIC over a container bridge.
		for name := range s.Networks {
			if network == "" || nicRank(name) < nicRank(network) || (nicRank(name) == nicRank(network) && name < network) {
				network = name
			}
		}
	}
	found := false
	for _, v := range s.Volumes {
		if v.Mount == mount {
			found = true
		}
	}
	if !found {
		mount = ""
		if len(s.Volumes) > 0 {
			mount = s.Volumes[0].Mount
		}
	}
	v := View{Current: s, Network: network, Mount: mount, History: make([]Point, 0, len(m.samples))}
	for _, p := range m.samples {
		row := Point{At: p.At, CPU: p.CPU, Memory: p.Memory}
		if rate, ok := p.Networks[network]; ok {
			row.Net = &rate
		}
		if rate, ok := p.IO[mount]; ok {
			row.Disk = &rate
		}
		v.History = append(v.History, row)
	}
	return v
}

func nicRank(name string) int {
	for _, prefix := range []string{"docker", "br-", "virbr", "utun", "awdl", "llw", "bridge", "tailscale"} {
		if strings.HasPrefix(name, prefix) {
			return 1
		}
	}
	return 0
}

type counters struct{ in, out uint64 }

func rate(now, prev counters, elapsed float64) (Rate, bool) {
	if elapsed <= 0 || now.in < prev.in || now.out < prev.out {
		return Rate{}, false
	}
	return Rate{float64(now.in-prev.in) / elapsed, float64(now.out-prev.out) / elapsed}, true
}
func utilization(now, prev cpu.TimesStat) (float64, bool) {
	activeAndIdle := func(stat cpu.TimesStat) float64 {
		return stat.User + stat.System + stat.Idle + stat.Nice + stat.Iowait + stat.Irq + stat.Softirq + stat.Steal
	}
	d := activeAndIdle(now) - activeAndIdle(prev)
	if d <= 0 {
		return 0, false
	}
	idle := now.Idle - prev.Idle + now.Iowait - prev.Iowait
	return math.Max(0, math.Min(100, 100*(1-idle/d))), true
}

type Source struct {
	// ComposeRoot comes exclusively from a local, trusted registration.
	ComposeRoot string
	Container   bool
	Host        func(context.Context) *Sample
}
type reader struct {
	Source
	last            time.Time
	prevCPU         []cpu.TimesStat
	prevNet, prevIO map[string]counters
	prevUsage       *uint64
	media           mediaProcess
}

// Run owns all counter baselines. Slow filesystem probes cannot stall CPU or
// network sampling and never accumulate additional goroutines on timeout.
func (m *Monitor) Run(ctx context.Context, src Source) {
	r := reader{Source: src}
	var volumes []Volume
	var volumeTime time.Time
	results := make(chan []Volume, 1)
	scanning := false
	ticker := time.NewTicker(Interval)
	defer ticker.Stop()
	for {
		if !scanning && time.Since(volumeTime) >= 30*time.Second {
			scanning = true
			go func() { results <- probe(src.volumes) }()
		}
		var sample *Sample
		if src.Host != nil {
			deadline, cancel := context.WithTimeout(ctx, time.Second)
			sample = src.Host(deadline)
			cancel()
		}
		if sample == nil {
			sample = probe(func() *Sample { return r.read(ctx, volumes) })
		}
		if sample != nil {
			m.publish(sample)
		}
	wait:
		for {
			select {
			case <-ctx.Done():
				return
			case volumes = <-results:
				scanning = false
				volumeTime = time.Now()
			case <-ticker.C:
				break wait
			}
		}
	}
}

func (r *reader) read(ctx context.Context, volumes []Volume) *Sample {
	now := time.Now()
	elapsed := now.Sub(r.last).Seconds()
	r.last = now
	s := &Sample{At: now.UnixMilli(), Scope: "host", Volumes: volumes, Networks: map[string]Rate{}, IO: map[string]Rate{}}
	if r.Container {
		s.Scope = "container"
		usage, memory := containerUsage(os.ReadFile)
		s.Memory = memory
		if usage != nil && r.prevUsage != nil && *usage >= *r.prevUsage && elapsed > 0 {
			cores := float64(*usage-*r.prevUsage) / 1e9 / elapsed
			s.CPU = &cores
		}
		r.prevUsage = usage
	} else {
		if r.ComposeRoot != "" {
			s.Scope = "docker-host"
			s.Media = probe(func() *MediaUsage { return r.media.sample(r.ComposeRoot, now) })
		}
		times, _ := cpu.TimesWithContext(ctx, true)
		if len(times) > 0 && len(times) == len(r.prevCPU) {
			total := 0.0
			for i, t := range times {
				value, ok := utilization(t, r.prevCPU[i])
				if !ok {
					value = 0
				}
				s.Cores = append(s.Cores, value)
				total += value
			}
			avg := total / float64(len(times))
			s.CPU = &avg
		}
		r.prevCPU = times
		if vm, err := mem.VirtualMemoryWithContext(ctx); err == nil && vm.Total > 0 && vm.Available <= vm.Total {
			used := vm.Total - vm.Available
			s.Memory = &used
			s.Total = vm.Total
			s.Cached = vm.Cached
		}
		var stats map[string]disk.IOCountersStat
		if len(volumes) > 0 {
			devices := make([]string, 0, len(volumes))
			for _, vol := range volumes {
				devices = append(devices, vol.device)
			}
			stats = probe(func() map[string]disk.IOCountersStat {
				data, _ := disk.IOCountersWithContext(ctx, devices...)
				return data
			})
		}
		next := map[string]counters{}
		for _, vol := range volumes {
			if d, ok := stats[vol.device]; ok {
				c := counters{d.ReadBytes, d.WriteBytes}
				next[vol.device] = c
				if prev, ok := r.prevIO[vol.device]; ok {
					if v, ok := rate(c, prev, elapsed); ok {
						s.IO[vol.Mount] = v
					}
				}
			}
		}
		r.prevIO = next
	}
	active := map[string]bool{}
	ifaces, _ := net.Interfaces()
	for _, i := range ifaces {
		if i.Flags&net.FlagUp != 0 && i.Flags&net.FlagLoopback == 0 && !strings.HasPrefix(i.Name, "veth") {
			active[i.Name] = true
		}
	}
	nics := probe(func() []gnet.IOCountersStat {
		v, _ := gnet.IOCountersWithContext(ctx, true)
		return v
	})
	next := map[string]counters{}
	sort.SliceStable(nics, func(i, j int) bool { return nicRank(nics[i].Name) < nicRank(nics[j].Name) })
	for _, n := range nics {
		if !active[n.Name] || len(next) >= 64 {
			continue
		}
		c := counters{n.BytesRecv, n.BytesSent}
		next[n.Name] = c
		if prev, ok := r.prevNet[n.Name]; ok {
			if v, ok := rate(c, prev, elapsed); ok {
				s.Networks[n.Name] = v
			}
		}
	}
	r.prevNet = next
	return s
}

// OS counter libraries sometimes panic on truncated command output (notably
// macOS netstat under restricted sysctl). Telemetry must never stop the service.
func probe[T any](read func() T) (result T) {
	defer func() {
		if recover() != nil {
			var empty T
			result = empty
		}
	}()
	return read()
}
