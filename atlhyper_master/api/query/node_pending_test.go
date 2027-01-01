package query

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

// justInstalled 头一分钟：负载、内存、磁盘占用有数，靠两次采样算的还没有
func justInstalled(name string) metrics.NodeMetrics {
	return metrics.NodeMetrics{NodeName: name, CPU: metrics.NodeCPU{Load1: 2, Cores: 4, FreqHz: []float64{1e9}, FreqMaxHz: 2e9},
		Memory: metrics.NodeMemory{UsagePct: 50}, Disks: []metrics.NodeDisk{{MountPoint: "/", UsagePct: 30, TotalBytes: 100}},
		Pending: []string{metrics.SectionCPU, metrics.SectionDisks, metrics.SectionPSI, metrics.SectionVMStat}}
}

// 还没有数的等级是不知道，不是正常；同一类里的瞬时值照常判
func TestNodeViews_PendingIsUnknown(t *testing.T) {
	v := nodeViews(t, justInstalled("node-1"))[0]
	lv := v.Levels
	for name, got := range map[string]model.HardwareStatus{"CPU": lv.CPU, "IO 等待": lv.IOWait, "盘的忙闲": lv.Disks[0].IOUtil, "压力": lv.PSI.IOFull, "缺页": lv.VMStat.MajorFaults} {
		if got != model.HardwareUnknown {
			t.Errorf("%s = %s，还没有数时是 unknown", name, got)
		}
	}
	if lv.CPULoad != model.HardwareGood || v.CPULoadPerCore == nil || lv.Disks[0].Usage != model.HardwareGood || lv.Memory != model.HardwareGood {
		t.Errorf("有数的照常：%+v", lv)
	}
}

func TestBuildHardwareRow_PendingCPU(t *testing.T) {
	nm := justInstalled("node-1")
	row := buildHardwareRow(&nm)
	if row.CPUUsage != nil {
		t.Errorf("CPU 还没有数：%+v", row.CPUUsage)
	}
	if row.CPUFreq == nil || row.MemUsage == nil || row.DiskUsage == nil {
		t.Errorf("有数的照常：%+v", row)
	}
}

// 平均只算有数的节点；一台都没有数时是「还没有数」，不是 0%；没采到的不算还没有数
func TestInfraSummary_PendingCPU(t *testing.T) {
	summaryOf := func(nodes ...metrics.NodeMetrics) *model.InfraSummary {
		return infraSummary(&cluster.ClusterSnapshot{Telemetry: cluster.TelemetryClickHouse,
			OTel: &cluster.OTelSnapshot{MetricsNodes: nodes, MetricsSummary: metrics.SummarizeNodes(nodes)}})
	}
	measured := metrics.NodeMetrics{NodeName: "node-2", CPU: metrics.NodeCPU{UsagePct: 40}, Memory: metrics.NodeMemory{UsagePct: 70}}

	if got := summaryOf(justInstalled("node-1")); !got.CPUPending || got.AvgCPUPct != nil || got.MaxCPUPct != nil || got.AvgMemPct == nil || *got.AvgMemPct != 50 {
		t.Errorf("一台都没有数：%+v", got)
	}
	if got := summaryOf(justInstalled("node-1"), measured); got.CPUPending || got.AvgCPUPct == nil || *got.AvgCPUPct != 40 {
		t.Errorf("有一台有数就用它的：%+v", got)
	}
	failed := measured
	failed.Unavailable = []string{metrics.SectionCPU}
	if got := summaryOf(failed); got.CPUPending || got.AvgCPUPct != nil || got.AvgMemPct == nil {
		t.Errorf("没采到不是还没有数，也不给 0：%+v", got)
	}
}
