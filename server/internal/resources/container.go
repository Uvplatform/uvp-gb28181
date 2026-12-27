package resources

import (
	"strconv"
	"strings"
)

// CPU is cumulative nanoseconds. Never infer a container limit from host RAM.
func containerUsage(read func(string) ([]byte, error)) (*uint64, *uint64) {
	number := func(path string) *uint64 {
		data, err := read("/sys/fs/cgroup/" + path)
		if err != nil {
			return nil
		}
		n, err := strconv.ParseUint(strings.TrimSpace(string(data)), 10, 64)
		if err != nil {
			return nil
		}
		return &n
	}
	var usage *uint64
	stats, _ := read("/sys/fs/cgroup/cpu.stat")
	for _, line := range strings.Split(string(stats), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == "usage_usec" {
			if n, err := strconv.ParseUint(fields[1], 10, 64); err == nil {
				n *= 1000
				usage = &n
			}
		}
	}
	if usage == nil {
		usage = number("cpuacct/cpuacct.usage")
	}
	if usage == nil {
		usage = number("cpu,cpuacct/cpuacct.usage")
	}
	memory := number("memory.current")
	if memory == nil {
		memory = number("memory/memory.usage_in_bytes")
	}
	return usage, memory
}
