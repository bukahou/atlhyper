package observe

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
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

// 系统盘是 LVM 卷时读写取不到：响应写明原因，页面不留一张空图
func TestDiskIOUnavailable_LVMVolume(t *testing.T) {
	lvm := metrics.NodeMetrics{NodeName: "n1", Disks: []metrics.NodeDisk{{Device: "/dev/sda1", MountPoint: "/boot"}, {Device: "/dev/mapper/vg0-root", MountPoint: "/"}}}
	plain := metrics.NodeMetrics{NodeName: "n2", Disks: []metrics.NodeDisk{{Device: "/dev/nvme0n1p2", MountPoint: "/"}}}
	otel := &cluster.OTelSnapshot{MetricsNodes: []metrics.NodeMetrics{lvm, plain}}
	if got := diskIOUnavailable(otel, "n1"); got != model.DiskIOUnavailableLVM {
		t.Errorf("LVM 卷：%q", got)
	}
	if got := diskIOUnavailable(otel, "n2"); got != "" {
		t.Errorf("普通分区：%q", got)
	}
	if got := diskIOUnavailable(nil, "n1"); got != "" {
		t.Errorf("没有快照：不下结论 %q", got)
	}
}
