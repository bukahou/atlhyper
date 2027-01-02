package infra

import (
	"slices"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/metrics"
)

func systemNode(name string, change func(nm *metrics.NodeMetrics)) model.NodeMetricsView {
	v := *gaugeNode(func(nm *metrics.NodeMetrics) {
		nm.NodeName, nm.Memory.UsagePct = name, 40
		nm.System.ConntrackEntries, nm.System.ConntrackLimit, nm.System.TimeSynced, nm.System.TimeSyncKnown = 10, 1000, true, true
		if change != nil {
			change(nm)
		}
	})
	v.Status = nodeStatus(&v)
	return v
}

// 连接跟踪表快满、没在对时的算有事的、排到前面、说得出是哪一样，外面的机器同样；被终止过进程的不算。首页的机器卡跟着它
func TestMachineRows_SystemTroubles(t *testing.T) {
	full := func(nm *metrics.NodeMetrics) { nm.System.ConntrackEntries = 960 }
	unsynced := func(nm *metrics.NodeMetrics) { nm.System.TimeSynced = false }
	vm := systemNode("vm-clock", unsynced)
	stub := homeStub{
		nodes: []model.NodeMetricsView{
			systemNode("node-a", nil),
			systemNode("node-clock", unsynced),
			systemNode("node-full", full),
			systemNode("node-killed", func(nm *metrics.NodeMetrics) {
				nm.Memory.OOMKillTotal, nm.Memory.OOMKillsRecent = 9, &metrics.OOMKills{Count: 9}
			}),
			systemNode("node-tight", func(nm *metrics.NodeMetrics) { nm.Memory.UsagePct = 82; full(nm); unsynced(nm) }),
		},
		outside: []model.MachineView{{Name: "vm-clock", State: model.MachineOK, Status: vm.Status, Reading: &vm, Docker: model.MachineDockerOff}},
	}
	out := machineRows(t, stub)
	names, said := []string{}, map[string][]string{}
	for _, r := range out.Rows {
		names = append(names, r.Name)
		said[r.Name] = []string{string(r.Tone), r.Status.Code}
		for _, s := range r.System {
			said[r.Name] = append(said[r.Name], s.Code)
		}
	}
	if want := []string{"node-full", "node-tight", "node-clock", "vm-clock", "node-a", "node-killed"}; !slices.Equal(names, want) || out.Troubled != 4 {
		t.Errorf("%d 台有事，%v，应为 %v", out.Troubled, names, want)
	}
	for name, want := range map[string][]string{
		"node-full":   {"crit", "conntrack", "conntrack"},
		"node-clock":  {"warn", "clock_unsynced", "clock_unsynced"},
		"vm-clock":    {"warn", "clock_unsynced", "clock_unsynced"},
		"node-tight":  {"crit", "memory_tight", "conntrack", "clock_unsynced"},
		"node-killed": {"ok", "ok"},
	} {
		if !slices.Equal(said[name], want) {
			t.Errorf("%s：%v，应为 %v", name, said[name], want)
		}
	}
	home := homeMachine(&out.Rows[1])
	if len(home.System) != 2 || home.System[0].Code != model.NodeStatusConntrack {
		t.Errorf("首页的机器卡：%+v", home.System)
	}
}
