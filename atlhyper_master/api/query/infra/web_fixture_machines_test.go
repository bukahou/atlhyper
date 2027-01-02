package infra

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/api/query/querytest"
	servicesquery "AtlHyper/atlhyper_master/api/query/services"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/metrics"
)

const gib = 1 << 30

// fixtureReading 一台机器的读数；数与网页测试里节点表的那几台对得上
func fixtureReading(name string, cpu, memory float64) metrics.NodeMetrics {
	total := int64(32 * gib)
	return metrics.NodeMetrics{NodeName: name, CPU: metrics.NodeCPU{UsagePct: cpu, Cores: 8, Load1: 3.2},
		Memory:      metrics.NodeMemory{UsagePct: memory, TotalBytes: total, AvailableBytes: int64(float64(total) * (100 - memory) / 100)},
		Disks:       []metrics.NodeDisk{{Device: "/dev/nvme0n1p2", MountPoint: "/", FSType: "ext4", TotalBytes: 500 * gib, AvailBytes: 230 * gib, UsagePct: 54, ReadBytesPerSec: 1.1e6, WriteBytesPerSec: 2.6e6, IOUtilPct: 4}, {Device: "/dev/nvme0n1p1", MountPoint: "/boot/efi", FSType: "vfat", TotalBytes: gib, UsagePct: 58}},
		Networks:    []metrics.NodeNetwork{{Interface: "eth0", Up: true, SpeedBps: 125e6, RxBytesPerSec: 2.2e6, TxBytesPerSec: 4.1e6}},
		Temperature: metrics.NodeTemperature{CPUTempC: 58, CPUMaxC: 90, CPUCritC: 100, Sensors: []metrics.TempSensor{{Chip: "coretemp", ChipName: "coretemp", Sensor: "Package id 0", CurrentC: 58, AvgC: new(float64(58)), MaxC: 90, CritC: 100}}}}
}

// fixtureTight 内存吃紧、网卡断过的那一台
func fixtureTight() metrics.NodeMetrics {
	nm := fixtureReading("node-2", 48.9, 87.4)
	nm.Networks[0].Carrier = &metrics.NetworkCarrier{Drops: 2, WindowSeconds: 86400}
	nm.Disks = append(nm.Disks, metrics.NodeDisk{Device: "/dev/sda1", MountPoint: "/data", FSType: "ext4", TotalBytes: 2000 * gib, AvailBytes: 310 * gib, UsagePct: 84.5, ReadBytesPerSec: 4e5, WriteBytesPerSec: 9.4e6, IOUtilPct: 11})
	return nm
}

// fixtureOutlook 系统盘不涨，/data 在涨，外接的大盘刚接上、历史不够
func fixtureOutlook(v *metrics.DiskVolume) model.DiskOutlook {
	switch v.Mount {
	case "/":
		return model.DiskOutlook{State: model.CapacityEtaNever}
	case "/data":
		days := 12.4
		return model.DiskOutlook{State: model.CapacityEtaDays, Days: &days, FullAt: "2027-02-14"}
	}
	return model.DiskOutlook{State: model.CapacityEtaInsufficient}
}

// fixtureVolumes 几台机器的各块盘：带在涨的数据盘的、带挂在两处的大盘的、系统盘是卷而启动分区快满了的
func fixtureVolumes() map[string][]model.NodeVolume {
	big, lvm := fixtureBig(), fixtureReading("lvm", 20, 40)
	lvm.Disks[0].Device, lvm.Disks[1].UsagePct, lvm.Disks[1].AvailBytes = "/dev/mapper/vg0-root", 93, gib*7/100
	out := map[string][]model.NodeVolume{}
	for _, nm := range []metrics.NodeMetrics{fixtureReading("node-1", 34.2, 61.8), fixtureTight(), big, lvm} {
		out[nm.NodeName] = nodeMetricsView(&nm, fixtureOutlook).Volumes
	}
	return out
}

// fixtureBig 带一块数据盘的那一台
func fixtureBig() metrics.NodeMetrics {
	nm := fixtureReading("node-3", 21.5, 44.1)
	nm.Disks = append(nm.Disks, metrics.NodeDisk{Device: "/dev/sda1", MountPoint: "/mnt/data", FSType: "ext4", TotalBytes: 8000 * gib, AvailBytes: 2300 * gib, UsagePct: 71},
		metrics.NodeDisk{Device: "/dev/sda1", MountPoint: "/srv/share/data", FSType: "ext4", TotalBytes: 8000 * gib, AvailBytes: 2300 * gib, UsagePct: 71})
	return nm
}

// fixtureRows 节点页那张表：三台节点，外面六台（好的、脚本失败的、容器停了的、没有声音的、平时会关机的、还没装上的）
func fixtureRows(t *testing.T) *model.MachineRows {
	t.Helper()
	view := func(nm metrics.NodeMetrics, role string, pods int) model.NodeMetricsView {
		v := nodeMetricsView(&nm, fixtureOutlook)
		v.Role, v.Pods, v.Status = role, pods, nodeStatus(&v)
		return v
	}
	now := time.Date(2027, 2, 1, 3, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) *string { at := stampOf(now.Add(-d)); return &at }
	disk := 72.0
	outside := func(name string, cpu, memory float64, change func(m *model.MachineView)) model.MachineView {
		nm := fixtureReading(name, cpu, memory)
		nm.Temperature, nm.Networks[0].SpeedBps, nm.Disks = metrics.NodeTemperature{}, 0, nm.Disks[:1]
		v := view(nm, "", 0)
		m := model.MachineView{Name: name, State: model.MachineOK, Status: v.Status, LastSeenAt: ago(8 * time.Second), Reading: &v, Scripts: &model.MachineScriptCounts{Own: 4}, Docker: model.MachineDockerMissing}
		if change != nil {
			change(&m)
		}
		return m
	}
	quiet := func(state model.MachineState, since time.Duration) func(m *model.MachineView) {
		return func(m *model.MachineView) {
			m.State, m.Reading, m.Scripts, m.Docker, m.DiskPct = state, nil, nil, model.MachineDockerWaiting, &disk
			m.Status, m.SilentSince, m.LastSeenAt = model.ViewStatus{Tone: model.ToneUnknown, Code: model.NodeStatusUnknown}, ago(since), ago(since)
		}
	}
	slow := 124.0
	out, err := (&HomeQuery{Nodes: homeStub{
		nodes:  []model.NodeMetricsView{view(fixtureReading("node-1", 34.2, 61.8), "control-plane", 14), view(fixtureTight(), "worker", 14), view(fixtureBig(), "worker", 14)},
		issues: []model.HardwareIssue{{NodeName: "report-vm", Part: model.HardwarePartDiskAwait, Status: model.HardwareWarn, Value: &slow, Unit: "ms", Device: "vda"}},
	}, Outside: homeStub{outside: []model.MachineView{
		outside("backup-01", 12, 38, nil),
		outside("report-vm", 11.6, 91.2, func(m *model.MachineView) { m.Scripts = &model.MachineScriptCounts{Own: 5, Failed: 1, Late: 1} }),
		outside("shop-docker", 22, 64, func(m *model.MachineView) {
			m.Scripts, m.Containers, m.Docker = &model.MachineScriptCounts{}, &model.MachineContainerCounts{Running: 2, Stopped: 2, Alerting: 1}, model.MachineDockerOK
		}),
		outside("edge-02", 0, 0, quiet(model.MachineSilent, 18*time.Minute)), outside("dev-desktop", 0, 0, quiet(model.MachineOff, 9*time.Hour)),
		{Name: "old-vm", State: model.MachineWaiting, Status: model.ViewStatus{Tone: model.ToneUnknown, Code: model.NodeStatusUnknown}, Docker: model.MachineDockerWaiting},
	}}}).ListMachineRows(t.Context(), "demo")
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// fixtureGauges 网页测试里几台机器的仪表：普通的、内存吃紧而且网卡断过的、带一块数据盘还在学的、虚拟机（没有温度，不知道网卡多快）、刚接上的、系统盘是卷的
func fixtureGauges() map[string]model.NodeGauges {
	usual := func(count int64, cpu, memory, disk float64) usualLookup {
		return func(metric string) *aiops.BaselineState {
			ema, ok := map[string]float64{"cpu_usage": cpu, "memory_usage": memory, "disk_usage": disk}[metric]
			if !ok {
				return nil
			}
			return &aiops.BaselineState{MetricName: metric, EMA: ema, Variance: 4, Count: count}
		}
	}
	learned := int64(aiops.ColdStartMinCount) + 300
	out := map[string]model.NodeGauges{}
	add := func(name string, nm metrics.NodeMetrics, learned usualLookup) {
		v := nodeMetricsView(&nm, fixtureOutlook)
		out[name] = nodeGauges(&v, learned)
	}
	add("node-1", fixtureReading("node-1", 34.2, 61.8), usual(learned, 33, 61, 54))
	add("node-2", fixtureTight(), usual(learned, 18, 62, 54))
	add("node-3", fixtureBig(), usual(40, 20, 44, 54))
	vm := fixtureReading("vm", 12, 38)
	vm.CPU.Cores, vm.Temperature, vm.Networks[0].SpeedBps = 2, metrics.NodeTemperature{}, 0
	vm.Disks = []metrics.NodeDisk{{Device: "/dev/vda1", MountPoint: "/", FSType: "ext4", TotalBytes: 30 * gib, AvailBytes: 12 * gib, UsagePct: 61, WriteBytesPerSec: 9e4, IOUtilPct: 0.4}}
	add("vm", vm, nil)
	fresh := fixtureReading("fresh", 0, 44)
	fresh.Pending = []string{metrics.SectionCPU, metrics.SectionDisks, metrics.SectionNetworks}
	add("fresh", fresh, nil)
	lvm := fixtureReading("lvm", 20, 40)
	lvm.Disks[0].Device = "/dev/mapper/vg0-root"
	add("lvm", lvm, nil)
	return out
}

// graphOfShops 样例里几个应用的依赖图（服务页那边算的）
func graphOfShops(t *testing.T, trouble bool) *model.ServiceMapView {
	t.Helper()
	snap, engine, colors := querytest.Shops(t, trouble)
	q := servicesquery.NewServicesQuery(&querytest.MockStore{Snap: snap}, engine)
	q.Colors = colors
	graph, err := q.GetServiceMap(t.Context(), "c1", nil)
	if err != nil {
		t.Fatal(err)
	}
	return graph
}

func homeAppsOf(t *testing.T, graph *model.ServiceMapView) *model.HomeApps {
	t.Helper()
	out, err := (&HomeQuery{Graph: homeStub{graph: graph}}).GetHomeApps(t.Context(), "c1")
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestWebFixtures_Machines(t *testing.T) {
	querytest.CheckWebFixtures(t, map[string]any{
		"machine-gauges": fixtureGauges(), "machine-rows": fixtureRows(t), "machine-volumes": fixtureVolumes(),
		"home-apps": homeAppsOf(t, graphOfShops(t, false)), "home-apps-trouble": homeAppsOf(t, graphOfShops(t, true)),
	})
}
