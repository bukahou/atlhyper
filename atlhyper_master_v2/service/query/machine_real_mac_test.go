package query

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master_v2/machines"
	agentmodel "AtlHyper/model_v3/agent"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/machine"
	"AtlHyper/model_v3/machine/macreading"
	"AtlHyper/model_v3/metrics"
)

// macPage 真的 Mac 报过的一次，从 Station 送来的那一份走到它那一页
func macPage(t *testing.T, change func(nm *metrics.NodeMetrics)) *model.MachineDetail {
	t.Helper()
	nm, err := macreading.FromStation()
	if err != nil {
		t.Fatal(err)
	}
	nm.Platform, nm.Uptime = machine.SystemMac, 7200 // 收快照时主控填的；跟着现在变的
	change(&nm)
	registry := &fakeRegistry{ready: true, machines: []machines.Machine{{ID: "1", ClusterID: "c1", Name: macreading.Name, LastSeenAt: machineNow,
		Installed: &machines.Installed{Program: "v1", System: machine.SystemMac, Model: "Mac mini (Mac16,10), Apple M4"}}}}
	q := NewMachineQuery(&machineStore{snap: &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{Machines: []metrics.NodeMetrics{nm}}}, status: agentmodel.StatusOnline}, MachineDeps{Registry: registry})
	d, err := q.GetMachine(context.Background(), "1")
	if err != nil || d.Node == nil {
		t.Fatalf("%+v %v", d, err)
	}
	return d
}

// 页面上写的每个数都是那台报的；它没有的几样（交换区、温度、忙闲、压力、校时）不当成零，也不因此说它有事
func TestGetMachine_RealMac(t *testing.T) {
	d := macPage(t, func(*metrics.NodeMetrics) {})
	m, node := d.Machine, d.Node
	if m.OS != "macOS 26.7.3" || m.Model == "" || m.CPUCores != 3 || m.MemoryBytes != 7516192768 || *m.CPUPct != 70 || *m.MemoryPct != 41.78 || *m.DiskPct != 71.21 || m.Status.Code != model.NodeStatusOK {
		t.Errorf("机器：%+v", m)
	}
	if node.Memory.AvailableBytes != 4375609344 || node.CPU.Load1 != 18.36 || node.CPU.Load5 != 27.93 || node.CPU.Load15 != 20.73 || node.Uptime != 7200 || node.Kernel != "25.6.0" || node.AgentMemoryBytes != 20<<20 {
		t.Errorf("读数：%+v", node.NodeMetrics)
	}
	if len(node.Volumes) != 1 || node.Volumes[0].Mount != "/" || !node.Volumes[0].Primary || node.Volumes[0].TotalBytes != 343073095680 || node.Volumes[0].AvailBytes != 98773533061 || node.Volumes[0].ReadBytesPerSec == nil || *node.Volumes[0].ReadBytesPerSec != 1<<20 {
		t.Errorf("盘：%+v", node.Volumes)
	}
	if len(node.Networks) != 1 || node.Networks[0].Interface != "en0" || !node.Networks[0].Up || node.Networks[0].RxBytesPerSec != 125000 || node.Networks[0].TxBytesPerSec != 25000 {
		t.Errorf("网卡：%+v", node.Networks)
	}
	if len(d.Hardware.Issues) != 0 {
		t.Errorf("硬件：%+v", d.Hardware)
	}
	for name, got := range map[string]model.HardwareStatus{"内存": node.Levels.Memory, "交换区": node.Levels.Swap, "等磁盘": node.Levels.IOWait, "校时": node.Levels.TimeSync, "熵": node.Levels.Entropy,
		"盘忙不忙": node.Levels.Disks[0].IOUtil, "文件数": node.Levels.Disks[0].Inode} {
		if got != model.HardwareUnknown {
			t.Errorf("%s判成了 %s", name, got)
		}
	}
	var gauges []string
	for _, g := range d.Gauges.Items { // 温度没有就不列；盘忙着多久、网卡多快说不出，不画弧
		gauges = append(gauges, fmt.Sprintf("%s %g %v", g.Key, g.Value, g.Fill != nil))
	}
	if want := []string{"cpu 70 true", "memory 41.8 true", "disk 71.2 true", "diskIO 3.145728e+06 false", "network 150000 false"}; !slices.Equal(gauges, want) {
		t.Errorf("仪表 %q，要 %q", gauges, want)
	}
}

// 旧版的 Agent、旧版的 Station 没有报它自己用着多少内存：接口里没有这一项，不是 0
func TestGetMachine_NoOwnMemory(t *testing.T) {
	for want, change := range map[bool]func(nm *metrics.NodeMetrics){true: func(*metrics.NodeMetrics) {}, false: func(nm *metrics.NodeMetrics) { nm.AgentMemoryBytes = 0 }} {
		body, err := json.Marshal(macPage(t, change).Node)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(string(body), `"agentMemoryBytes"`); got != want {
			t.Errorf("有没有这一项：%v，要 %v", got, want)
		}
	}
}
