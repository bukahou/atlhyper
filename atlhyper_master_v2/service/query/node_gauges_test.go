package query

import (
	"testing"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/metrics"
)

func gaugeNode(change func(nm *metrics.NodeMetrics)) *model.NodeMetricsView {
	nm := metrics.NodeMetrics{NodeName: "node-1", CPU: metrics.NodeCPU{UsagePct: 62.04, Cores: 8}, Memory: metrics.NodeMemory{UsagePct: 92, TotalBytes: 16 << 30, AvailableBytes: 1 << 30},
		Disks: []metrics.NodeDisk{
			{Device: "/dev/sda1", MountPoint: "/", UsagePct: 46, TotalBytes: 1000, AvailBytes: 540, ReadBytesPerSec: 100, WriteBytesPerSec: 300, IOUtilPct: 12},
			{Device: "/dev/sda2", MountPoint: "/boot/efi", UsagePct: 60, TotalBytes: 10},
			{Device: "/dev/sdb1", MountPoint: "/data", UsagePct: 58, TotalBytes: 8000, AvailBytes: 3360},
		},
		Networks:    []metrics.NodeNetwork{{Interface: "eno1", Up: true, SpeedBps: 1000, RxBytesPerSec: 180, TxBytesPerSec: 40}, {Interface: "lo", Up: true, RxBytesPerSec: 9999}},
		Temperature: metrics.NodeTemperature{CPUTempC: 50, CPUMaxC: 80, CPUCritC: 100, Sensors: []metrics.TempSensor{{Chip: "coretemp", Sensor: "temp1", CurrentC: 50, MaxC: 80, CritC: 100}}}}
	if change != nil {
		change(&nm)
	}
	v := nodeMetricsView(&nm)
	return &v
}

func gaugeOf(g model.NodeGauges, key model.NodeGaugeKey) *model.NodeGauge {
	for i := range g.Items {
		if g.Items[i].Key == key {
			return &g.Items[i]
		}
	}
	return nil
}

func TestNodeGauges(t *testing.T) {
	g := nodeGauges(gaugeNode(nil), nil)
	want := []struct {
		key         model.NodeGaugeKey
		value, fill float64
		tone        model.Tone
	}{
		{model.GaugeCPU, 62, 62, model.ToneOK}, {model.GaugeMemory, 92, 92, model.ToneCrit},
		{model.GaugeDisk, 58, 58, model.ToneOK}, // 最满的是 /data；/boot/efi 更满，但那是启动分区
		{model.GaugeDiskIO, 400, 12, model.ToneOK}, {model.GaugeNetwork, 220, 18, model.ToneUnknown},
		{model.GaugeTemp, 50, 50, model.ToneOK},
	}
	if len(g.Items) != len(want) || len(g.Absent) != 0 {
		t.Fatalf("%+v", g)
	}
	for i, w := range want {
		if got := g.Items[i]; got.Key != w.key || got.Value != w.value || got.Fill == nil || *got.Fill != w.fill || got.Tone != w.tone || got.Usual != nil {
			t.Errorf("第 %d 个：%+v，要 %+v", i, got, w)
		}
	}
	if d := gaugeOf(g, model.GaugeDisk); d.Mount != "/data" || d.Free != 3360 {
		t.Errorf("最满的盘：%+v", d)
	}
}

// 启动分区快满了也是事：这时算它
func TestNodeGauges_BootPartitionOnlyWhenTight(t *testing.T) {
	g := nodeGauges(gaugeNode(func(nm *metrics.NodeMetrics) { nm.Disks[1].UsagePct = 97 }), nil)
	if d := gaugeOf(g, model.GaugeDisk); d.Mount != "/boot/efi" || d.Tone != model.ToneCrit {
		t.Errorf("%+v", d)
	}
}

// 取不到的各写为什么，⛔ 不给一个 0
func TestNodeGauges_Absent(t *testing.T) {
	for name, c := range map[string]struct {
		change func(nm *metrics.NodeMetrics)
		want   []model.NodeGaugeAbsent
	}{
		"虚拟机没有温度": {func(nm *metrics.NodeMetrics) { nm.Temperature = metrics.NodeTemperature{} }, []model.NodeGaugeAbsent{{Key: model.GaugeTemp, Reason: "unavailable"}}},
		"系统盘是卷":   {func(nm *metrics.NodeMetrics) { nm.Disks[0].Device = "/dev/mapper/vg-root" }, []model.NodeGaugeAbsent{{Key: model.GaugeDiskIO, Reason: "lvm_volume"}}},
		"认不出是哪块盘": {func(nm *metrics.NodeMetrics) { nm.Disks[0].Device, nm.Disks[0].IOUnknown = "/dev/root", true }, []model.NodeGaugeAbsent{{Key: model.GaugeDiskIO, Reason: "root_device"}}},
		"刚接上": {func(nm *metrics.NodeMetrics) {
			nm.Pending = []string{metrics.SectionCPU, metrics.SectionDisks, metrics.SectionNetworks}
		},
			[]model.NodeGaugeAbsent{{Key: model.GaugeCPU, Reason: "pending"}, {Key: model.GaugeDiskIO, Reason: "pending"}, {Key: model.GaugeNetwork, Reason: "pending"}}},
		"磁盘没有采到": {func(nm *metrics.NodeMetrics) { nm.Unavailable = []string{metrics.SectionDisks} },
			[]model.NodeGaugeAbsent{{Key: model.GaugeDisk, Reason: "unavailable"}, {Key: model.GaugeDiskIO, Reason: "unavailable"}}},
	} {
		g := nodeGauges(gaugeNode(c.change), nil)
		if len(g.Absent) != len(c.want) || len(g.Items) != 6-len(c.want) {
			t.Errorf("%s：%+v", name, g)
			continue
		}
		for i := range c.want {
			if g.Absent[i] != c.want[i] {
				t.Errorf("%s：%+v，要 %+v", name, g.Absent[i], c.want[i])
			}
		}
	}
	// 不知道网卡多快：数照给，不说占几成
	g := nodeGauges(gaugeNode(func(nm *metrics.NodeMetrics) { nm.Networks[0].SpeedBps = 0 }), nil)
	if n := gaugeOf(g, model.GaugeNetwork); n == nil || n.Fill != nil || n.Value != 220 {
		t.Errorf("%+v", n)
	}
}

// 与平时比：范围就是判异常的那一个；还在学的照实说；学过的磁盘只有主磁盘，最满的是别的盘时不拿来比
func TestNodeGauges_Usual(t *testing.T) {
	learned := func(count int64) usualLookup {
		return func(metric string) *aiops.BaselineState {
			return &aiops.BaselineState{MetricName: metric, EMA: map[string]float64{"cpu_usage": 20, "memory_usage": 91, "disk_usage": 90}[metric], Variance: 1, Count: count}
		}
	}
	g := nodeGauges(gaugeNode(nil), learned(aiops.ColdStartMinCount+1))
	if u := gaugeOf(g, model.GaugeCPU).Usual; u == nil || u.Against != model.UsualHigher || u.Value != 20 || u.Delta != 42 {
		t.Errorf("CPU：%+v", u)
	}
	if u := gaugeOf(g, model.GaugeMemory).Usual; u == nil || u.Against != model.UsualSame {
		t.Errorf("内存：%+v", u)
	}
	if u := gaugeOf(g, model.GaugeDisk).Usual; u != nil {
		t.Errorf("/data 没有学过：%+v", u)
	}
	g = nodeGauges(gaugeNode(func(nm *metrics.NodeMetrics) { nm.Disks = nm.Disks[:1] }), learned(aiops.ColdStartMinCount+1))
	if u := gaugeOf(g, model.GaugeDisk).Usual; u == nil || u.Against != model.UsualLower || u.Delta != -44 {
		t.Errorf("主磁盘：%+v", u)
	}
	g = nodeGauges(gaugeNode(nil), learned(3))
	if u := gaugeOf(g, model.GaugeCPU).Usual; u == nil || u.Against != model.UsualLearning || u.Samples != 3 || u.LearnAfter != aiops.ColdStartMinCount {
		t.Errorf("还在学：%+v", u)
	}
}
