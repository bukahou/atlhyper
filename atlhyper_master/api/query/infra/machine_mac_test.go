package infra

import (
	"slices"
	"testing"

	"AtlHyper/atlhyper_master/machines"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/machine"
	"AtlHyper/model/metrics"
)

// busyMac 一台正在转码的 Mac：处理器用满、很热，内存与交换区用了大半（macOS 平时就这样），盘里还有地方
func busyMac(platform string) *metrics.NodeMetrics {
	return &metrics.NodeMetrics{
		NodeName: "mini", Platform: platform, OS: "macOS 26.6.2", Pending: []string{metrics.SectionPSI, metrics.SectionVMStat},
		CPU:    metrics.NodeCPU{UsagePct: 99, Cores: 10, Load1: 11},
		Memory: metrics.NodeMemory{TotalBytes: 16e9, AvailableBytes: 1e9, UsagePct: 93.75, SwapTotalBytes: 2e9, SwapFreeBytes: 1e8, SwapUsagePct: 95},
		Disks: []metrics.NodeDisk{
			{Device: "/dev/disk0", MountPoint: "/", FSType: "apfs", TotalBytes: 494e9, AvailBytes: 120e9, UsagePct: 75.7, ReadBytesPerSec: 5e6, WriteBytesPerSec: 1e6},
			{Device: "/dev/disk8", MountPoint: "/Volumes/Camera", FSType: "exfat", TotalBytes: 1e12, AvailBytes: 4e11, UsagePct: 60},
		},
		Temperature: metrics.NodeTemperature{CPUTempC: 101, Sensors: []metrics.TempSensor{{Chip: "cpu_thermal", ChipName: "cpu_thermal", Sensor: "temp1", CurrentC: 101, AvgC: new(float64(101))}, {Chip: "nvme", ChipName: "nvme", Sensor: "temp1", CurrentC: 41, AvgC: new(float64(41))}}},
	}
}

// Mac 上没有的几样（校时、熵、盘忙着多久、等磁盘的时间）不当成零；内存、交换区、处理器温度没有可靠的线，只写读数不判
func TestMacIsNotJudgedByLinuxRules(t *testing.T) {
	nm := busyMac(machine.SystemMac)
	v := nodeMetricsView(nm, nil)
	for name, got := range map[string]model.HardwareStatus{"内存": v.Levels.Memory, "交换区": v.Levels.Swap, "等磁盘": v.Levels.IOWait, "校时": v.Levels.TimeSync, "熵": v.Levels.Entropy,
		"卡在读写上的进程": v.Levels.ProcsBlocked, "盘忙不忙": v.Levels.Disks[0].IOUtil, "文件数": v.Levels.Disks[0].Inode, "被系统杀掉": v.Levels.OOMKill} {
		if got != model.HardwareUnknown {
			t.Errorf("%s判成了 %s", name, got)
		}
	}
	if s := nodeStatus(&v); s.Code != model.NodeStatusOK {
		t.Errorf("状态是 %+v", s)
	}
	gauges := nodeGauges(&v, nil)
	for _, g := range gauges.Items {
		switch g.Key {
		case model.GaugeDiskIO:
			if g.Fill != nil || g.Tone != model.ToneUnknown || g.Value != 6e6 {
				t.Errorf("磁盘读写：%+v", g)
			}
		case model.GaugeTemp:
			if g.Fill != nil || g.Of != 0 || g.Tone != model.ToneUnknown || g.Value != 101 {
				t.Errorf("温度：%+v", g)
			}
		case model.GaugeMemory:
			if g.Tone != model.ToneUnknown || g.Value != 93.8 {
				t.Errorf("内存：%+v", g)
			}
		}
	}
	if len(gauges.Items) != 6 {
		t.Errorf("仪表有 %d 个", len(gauges.Items))
	}
	if h := machineHardware([]metrics.NodeMetrics{*nm}); len(h.Issues) != 0 || h.Checks != 1 { // CPU 温度不判，不算查过
		t.Errorf("硬件：%+v", h)
	}
	if len(v.Volumes) != 2 || v.Volumes[0].Mount != "/" || !v.Volumes[0].Primary || v.Volumes[1].Volume.System {
		t.Errorf("盘：%+v", v.Volumes)
	}
}

// 同样的读数，不是 Mac 的照旧判
func TestLinuxMachineIsStillJudged(t *testing.T) {
	nm := busyMac("")
	nm.System.TimeSyncKnown = true
	v := nodeMetricsView(nm, nil)
	if v.Levels.Memory != model.HardwareCrit || v.Levels.Swap != model.HardwareCrit || v.Levels.TimeSync != model.HardwareCrit || nodeStatus(&v).Code != model.NodeStatusMemoryTight {
		t.Errorf("%+v", v.Levels)
	}
	nm.HardwareProfile = metrics.ProfileDesk
	if h := machineHardware([]metrics.NodeMetrics{*nm}); len(h.Issues) == 0 {
		t.Error("101 °C 没有说")
	}
}

func TestLacksOf(t *testing.T) {
	for _, in := range []*machines.Installed{nil, {}} {
		if l := lacksOf(in); l.Why != model.LacksNothing || l.Collect == nil || l.Measures == nil || len(l.Collect)+len(l.Measures) != 0 {
			t.Errorf("%+v：%+v", in, l)
		}
	}
	l := lacksOf(&machines.Installed{System: machine.SystemMac})
	if l.Why != model.LacksMac || !slices.Contains(l.Collect, model.LacksDocker) || !slices.Contains(l.Measures, model.LacksMemPressure) {
		t.Errorf("%+v", l)
	}
}
