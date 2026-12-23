package node

import "time"

// CapacityThresholdPortUsage 端口使用率超过此阈值视为接近容量(0.8 = 80%)
const CapacityThresholdPortUsage = 0.8

// CapacityThresholdCPU CPU 负载超过此阈值视为接近容量(0.8 = 80%)
const CapacityThresholdCPU = 0.8

// ZLM PortManager::setRange uses [ceil(start/2), floor(end/2)).
// The fixed rtp_proxy listener may overlap the dynamic pool.
func (n Node) pairRange() (first, end int) {
	if n.EffectiveRTPReceiveMode() == "single" || n.RTPPortStart < 1 || n.RTPPortEnd > 65535 {
		return 0, 0
	}
	return (n.RTPPortStart + 1) / 2, n.RTPPortEnd / 2
}

func (n Node) CountRTPPairs(ports []int) int {
	first, end := n.pairRange()
	used := make(map[int]struct{})
	for _, port := range ports {
		pair := port / 2
		if pair >= first && pair < end && pair != n.RTPProxyPort/2 {
			used[pair] = struct{}{}
		}
	}
	return len(used)
}

// PortUsage uses only dynamic RTP listeners. MediaSource counts protocol
// outputs, including HLS and RTSP generated from the same input.
func (n Node) PortUsage() float64 {
	first, end := n.pairRange()
	total := end - first
	if fixed := n.RTPProxyPort / 2; fixed >= first && fixed < end {
		total--
	}
	// A failed collector must not permanently exclude a recovered node.
	if total <= 0 || n.Stats.RTPPairsSampledAt.IsZero() || time.Since(n.Stats.RTPPairsSampledAt) > 65*time.Second {
		return 0
	}
	return float64(n.Stats.RTPPairsInUse) / float64(total)
}

// CPULoad 综合 CPU 负载(网络 + 工作线程加权)
func (n Node) CPULoad() float64 {
	return n.Stats.NetThreadLoadAvg*0.6 + n.Stats.WorkThreadLoadAvg*0.4
}

// IsNearCapacity 是否接近容量(端口使用 >= 80% 或 CPU >= 80%)
//
// 调度器 Pick 时会自动跳过 NearCapacity 节点;UI 上黄色高亮提示运维。
func (n Node) IsNearCapacity() bool {
	return n.PortUsage() >= CapacityThresholdPortUsage || n.CPULoad() >= CapacityThresholdCPU
}
