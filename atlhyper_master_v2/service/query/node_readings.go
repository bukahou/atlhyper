package query

import (
	"slices"

	"AtlHyper/atlhyper_master_v2/model"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

// 节点的读数从哪来：装了遥测时是采集器抓的 node-exporter；没有装时按 K8s 的节点与 metrics-server 拼出 CPU、内存用量，
// 其余各类标成没采到。装了而这一轮没有的，⛔ 不拿 metrics-server 顶上：那是采集出了问题，要看得出来

// sectionsBeyondK8s metrics-server 给不出的各类读数
var sectionsBeyondK8s = []string{metrics.SectionTCP, metrics.SectionSystem, metrics.SectionDisks, metrics.SectionNetworks,
	metrics.SectionTemperature, metrics.SectionHardware, metrics.SectionPSI, metrics.SectionVMStat, metrics.SectionSystemInfo}

// nodeReadings 各节点的读数；还没有时为 nil
func nodeReadings(snap *cluster.ClusterSnapshot) []metrics.NodeMetrics {
	switch {
	case snap == nil:
		return nil
	case snap.TelemetryNotInstalled():
		out := make([]metrics.NodeMetrics, 0, len(snap.Nodes))
		for i := range snap.Nodes {
			out = append(out, k8sNodeReading(&snap.Nodes[i], snap))
		}
		return out
	case snap.OTel == nil:
		return nil
	}
	return snap.OTel.MetricsNodes
}

// k8sNodeReading 一台节点：总量取 K8s 的容量，用量取 metrics-server；没装 metrics-server、写法认不出时这一项标成没采到
func k8sNodeReading(n *cluster.Node, snap *cluster.ClusterSnapshot) metrics.NodeMetrics {
	nm := metrics.NodeMetrics{NodeName: n.GetName(), NodeIP: n.Addresses.InternalIP, Timestamp: snap.FetchedAt,
		Kernel: n.Info.KernelVersion, Unavailable: append([]string{}, sectionsBeyondK8s...)}
	cores, _ := model_v3.ParseCPU(n.Capacity.CPU)
	total, _ := model_v3.ParseMemory(n.Capacity.Memory)
	nm.CPU.Cores, nm.Memory.TotalBytes = int(cores/1000), total

	var usage cluster.NodeResourceUsage
	if n.Metrics != nil {
		usage = *n.Metrics
	}
	if used, ok := model_v3.ParseCPU(usage.CPU.Usage); ok && usage.CPU.Usage != "" && cores > 0 {
		nm.CPU.UsagePct = pctOf(used, cores)
	} else {
		nm.Unavailable = append(nm.Unavailable, metrics.SectionCPU)
	}
	if used, ok := model_v3.ParseMemory(usage.Memory.Usage); ok && usage.Memory.Usage != "" && total > 0 {
		nm.Memory.UsagePct, nm.Memory.AvailableBytes = pctOf(used, total), max(total-used, 0)
	} else {
		nm.Unavailable = append(nm.Unavailable, metrics.SectionMemory)
	}
	return nm
}

// buildNodeViews 节点读数附上派生值、等级与节点表要的几列；还没有读数时为 nil
func (q *OTelQuery) buildNodeViews(clusterID string, snap *cluster.ClusterSnapshot, readings []metrics.NodeMetrics) []model.NodeMetricsView {
	views := make([]model.NodeMetricsView, 0, len(readings))
	for i := range readings {
		view := nodeMetricsView(&readings[i], outlookOf(q.disks, clusterID, readings[i].NodeName))
		if q.health != nil {
			view.Health = q.health.View(clusterID, &readings[i], view.Volumes, false)
		}
		if snap.TelemetryNotInstalled() {
			// metrics-server 只有用量：同在 CPU、内存两类里的负载、IO 等待、交换区、OOM 都没有量
			view.CPULoadPerCore = nil
			view.Health.Reader = model.HealthReader{State: model.HealthReaderSilent} // 没有装遥测：不是 Station 旧
			view.Levels.CPULoad, view.Levels.IOWait = model.HardwareUnknown, model.HardwareUnknown
			view.Levels.Swap, view.Levels.OOMKill = model.HardwareUnknown, model.HardwareUnknown
		}
		views = append(views, view)
	}
	fillNodeRows(views, snap)
	return views
}

// nodeUsage 有几台、平均与最高；还没有时为 nil。没有装遥测时平均只算量到用量的节点（一台都没有就是没有，不给 0%），在线按 K8s 的就绪数。
// 装了而一台都没有读数时（报上来的是全零的概览，或存储还没就绪没查到）：平均与最高给空，有几台、几台在线按 K8s 的
func nodeUsage(snap *cluster.ClusterSnapshot, readings []metrics.NodeMetrics) *model.NodeUsage {
	if !snap.TelemetryNotInstalled() {
		if snap == nil || snap.OTel == nil {
			return nil
		}
		unread := snap.OTel.Unread(cluster.OTelSignalNodeMetrics)
		if snap.OTel.MetricsSummary == nil && !unread {
			return nil
		}
		if unread || snap.OTel.MetricsSummary.TotalNodes == 0 {
			return &model.NodeUsage{TotalNodes: nodesInK8s(snap), OnlineNodes: nodesReady(snap)}
		}
		usage := model.NodeUsageOf(*snap.OTel.MetricsSummary)
		if len(readings) > 0 && !slices.ContainsFunc(readings, func(n metrics.NodeMetrics) bool { return n.HasRates(metrics.SectionCPU) }) {
			usage.AvgCPUPct, usage.MaxCPUPct = nil, nil // 一台都还不知道：不是 0%
		}
		return &usage
	}
	var measured []metrics.NodeMetrics
	for i := range readings {
		if un := unavailableSections(&readings[i]); !un[metrics.SectionCPU] && !un[metrics.SectionMemory] {
			measured = append(measured, readings[i])
		}
	}
	if len(measured) == 0 {
		return nil
	}
	usage := model.NodeUsageOf(*metrics.SummarizeNodes(measured))
	usage.TotalNodes, usage.OnlineNodes = nodesInK8s(snap), nodesReady(snap)
	return &usage
}

// cpuPending 各台的 CPU 都还没有数（刚装好的头一分钟）；有一台有数、或是没采到的不算
func cpuPending(readings []metrics.NodeMetrics) bool {
	waiting := false
	for i := range readings {
		if readings[i].HasRates(metrics.SectionCPU) {
			return false
		}
		waiting = waiting || slices.Contains(readings[i].Pending, metrics.SectionCPU)
	}
	return waiting
}

// nodesInK8s K8s 里有几台节点；一台都没列到（这一轮没采到）时为 nil：不知道，不是 0 台
func nodesInK8s(snap *cluster.ClusterSnapshot) *int {
	if len(snap.Nodes) == 0 {
		return nil
	}
	n := len(snap.Nodes)
	return &n
}

// nodesReady 其中几台就绪；同上
func nodesReady(snap *cluster.ClusterSnapshot) *int {
	if len(snap.Nodes) == 0 {
		return nil
	}
	ready := 0
	for i := range snap.Nodes {
		if snap.Nodes[i].IsReady() {
			ready++
		}
	}
	return &ready
}
