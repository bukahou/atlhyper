package observe

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

func TestNodeHistoryFromConcentrator_PressureIOAndNetwork(t *testing.T) {
	at := time.Date(2026, 11, 30, 5, 0, 0, 0, time.UTC)
	data := buildNodeHistoryFromConcentrator([]cluster.NodeMetricsPoint{{
		Timestamp: at, MemSomePct: 18, DiskReadBps: 30e6, DiskWriteBps: 12e6, NetRxBps: 10e6, NetTxBps: 4.75e6,
	}})
	for key, want := range map[string]float64{"memPressure": 18, "diskIO": 42e6, "network": 14.75e6} {
		if len(data[key]) != 1 || data[key][0].Value != want || data[key][0].Timestamp != "2026-11-30T05:00:00Z" {
			t.Errorf("%s = %+v，want %v", key, data[key], want)
		}
	}
}

// 最近 15 分钟（快照时间线）也有网络：与预聚合同一个口径（所有在用、不是 lo 的网卡收 + 发）
func TestNodeHistoryFromTimeline_Network(t *testing.T) {
	at := time.Date(2026, 11, 30, 5, 0, 0, 0, time.UTC)
	node := metrics.NodeMetrics{NodeName: "n1", Networks: []metrics.NodeNetwork{
		{Interface: "eth0", Up: true, RxBytesPerSec: 10e6, TxBytesPerSec: 4e6},
		{Interface: "lo", Up: true, RxBytesPerSec: 99e6, TxBytesPerSec: 99e6},
		{Interface: "eth1", Up: false, RxBytesPerSec: 1, TxBytesPerSec: 1},
	}}
	data := buildNodeHistoryFromTimeline([]cluster.OTelEntry{{Timestamp: at, Snapshot: &cluster.OTelSnapshot{MetricsNodes: []metrics.NodeMetrics{node}}}}, "n1")
	if len(data["network"]) != 1 || data["network"][0].Value != 14e6 {
		t.Errorf("network = %+v，want 14e6", data["network"])
	}
}

// 刚接上、CPU 还没有数的那一份不进曲线：画成 0 会像是突然闲下来
func TestNodeHistoryFromTimeline_SkipsPending(t *testing.T) {
	at := time.Date(2026, 11, 30, 5, 0, 0, 0, time.UTC)
	entry := func(at time.Time, n metrics.NodeMetrics) cluster.OTelEntry {
		return cluster.OTelEntry{Timestamp: at, Snapshot: &cluster.OTelSnapshot{MetricsNodes: []metrics.NodeMetrics{n}}}
	}
	data := buildNodeHistoryFromTimeline([]cluster.OTelEntry{
		entry(at, metrics.NodeMetrics{NodeName: "n1", Pending: []string{metrics.SectionCPU}}),
		entry(at.Add(30*time.Second), metrics.NodeMetrics{NodeName: "n1", CPU: metrics.NodeCPU{UsagePct: 12}}),
	}, "n1")
	if len(data["cpu"]) != 1 || data["cpu"][0].Value != 12 || len(data["network"]) != 1 {
		t.Errorf("只该有后一份：%+v", data)
	}
}

// 拆开的几条合起来就是那条总的；两层（时间线、预聚合）给同一组曲线
func TestNodeHistory_SplitAddsUp(t *testing.T) {
	at := time.Date(2026, 11, 30, 5, 0, 0, 0, time.UTC)
	node := metrics.NodeMetrics{NodeName: "n1", CPU: metrics.NodeCPU{UsagePct: 60, UserPct: 40, SystemPct: 10, IOWaitPct: 5},
		Disks:    []metrics.NodeDisk{{Device: "/dev/sda1", MountPoint: "/", ReadBytesPerSec: 30, WriteBytesPerSec: 12}},
		Networks: []metrics.NodeNetwork{{Interface: "eth0", Up: true, RxBytesPerSec: 10, TxBytesPerSec: 4}}}
	want := map[string]float64{"cpu": 60, "cpuUser": 40, "cpuSystem": 10, "cpuIOWait": 5, "cpuOther": 5, "diskIO": 42, "diskRead": 30, "diskWrite": 12, "network": 14, "netRx": 10, "netTx": 4}
	for name, data := range map[string]map[string][]model.TimeSeriesPoint{
		"时间线": buildNodeHistoryFromTimeline([]cluster.OTelEntry{{Timestamp: at, Snapshot: &cluster.OTelSnapshot{MetricsNodes: []metrics.NodeMetrics{node}}}}, "n1"),
		"预聚合": buildNodeHistoryFromConcentrator([]cluster.NodeMetricsPoint{{Timestamp: at, CPUPct: 60, UserPct: 40, SystemPct: 10, IOWaitPct: 5, DiskReadBps: 30, DiskWriteBps: 12, NetRxBps: 10, NetTxBps: 4}}),
	} {
		if len(data) != len(nodeHistoryKeys) {
			t.Errorf("%s 有 %d 条，要 %d 条", name, len(data), len(nodeHistoryKeys))
		}
		for key, v := range want {
			if len(data[key]) != 1 || data[key][0].Value != v {
				t.Errorf("%s 的 %s = %+v，要 %v", name, key, data[key], v)
			}
		}
	}
}
