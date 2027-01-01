package query

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/metrics"
)

func machineRows(t *testing.T, s homeStub) *model.MachineRows {
	t.Helper()
	out, err := (&HomeQuery{nodes: s, outside: s}).ListMachineRows(t.Context(), "c1")
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// 一张表：有事的在前，正常的里节点在前、按名字；登记了还没装上的最后
func TestMachineRows_Order(t *testing.T) {
	node := func(name string, change func(nm *metrics.NodeMetrics)) model.NodeMetricsView {
		v := *gaugeNode(func(nm *metrics.NodeMetrics) {
			nm.NodeName, nm.Memory.UsagePct = name, 40
			if change != nil {
				change(nm)
			}
		})
		v.Status = nodeStatus(&v)
		return v
	}
	since, disk := "2026-12-30T00:00:00Z", 71.0
	outside := func(name string, state model.MachineState, change func(m *model.MachineView)) model.MachineView {
		m := model.MachineView{Name: name, State: state, Status: model.ViewStatus{Tone: model.ToneOK, Code: model.NodeStatusOK}, Docker: model.MachineDockerOff}
		if change != nil {
			change(&m)
		}
		return m
	}
	out := machineRows(t, homeStub{
		nodes: []model.NodeMetricsView{node("node-b", nil), node("node-a", nil),
			node("node-hot", nil), node("node-full", func(nm *metrics.NodeMetrics) { nm.Disks[2].UsagePct, nm.Disks[2].AvailBytes = 99, 80 }), node("node-nic", func(nm *metrics.NodeMetrics) { nm.Networks[0].Carrier = &metrics.NetworkCarrier{Drops: 2} })},
		unread: []model.UnreadNode{{Name: "node-gone"}, {Name: "node-quiet", Ready: true}},
		issues: []model.HardwareIssue{{NodeName: "node-hot", Part: "cpu_temp", Status: model.HardwareWarn}},
		outside: []model.MachineView{outside("vm-ok", model.MachineOK, nil), outside("vm-new", model.MachineWaiting, nil),
			outside("vm-silent", model.MachineSilent, func(m *model.MachineView) { m.SilentSince, m.DiskPct = &since, &disk }),
			outside("vm-off", model.MachineOff, func(m *model.MachineView) { m.SilentSince = &since }),
			outside("vm-job", model.MachineOK, func(m *model.MachineView) { m.Scripts = &model.MachineScriptCounts{Own: 3, Failed: 1} }),
			outside("vm-docker", model.MachineOK, func(m *model.MachineView) { m.Docker = model.MachineDockerGone })},
	})
	body, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	contract.AssertValid(t, http.MethodGet, "/api/v2/observe/machines", http.StatusOK, body)
	names := []string{}
	byName := map[string]*model.MachineRow{}
	for i := range out.Rows {
		names, byName[out.Rows[i].Name] = append(names, out.Rows[i].Name), &out.Rows[i]
	}
	if want := []string{"node-full", "node-gone", "vm-silent", "vm-job", "node-hot", "node-nic", "vm-docker", "node-a", "node-b", "node-quiet", "vm-ok", "vm-off", "vm-new"}; !slices.Equal(names, want) {
		t.Fatalf("先后\n%v\n要\n%v", names, want)
	}
	if out.Troubled != 7 || out.HardwareChecks != 8 || out.NodesMissing {
		t.Errorf("%d 台有事，查了 %d 项", out.Troubled, out.HardwareChecks)
	}
	// 数据盘快满了：状态说磁盘，点名是哪一块，仪表照旧是系统盘的数
	if r := byName["node-full"]; r.Status.Code != model.NodeStatusDisk || r.NamedVolume == nil || r.NamedVolume.Mount != "/data" || gaugeOf(r.Gauges, model.GaugeDisk).Mount != "/" {
		t.Errorf("%+v", r)
	}
	if r := byName["node-a"]; r.NamedVolume != nil {
		t.Errorf("没有事的不点名：%+v", r.NamedVolume)
	}
	// 不在线与没有读数是两回事，都不写成 0
	if r := byName["node-gone"]; r.Status.Code != model.NodeStatusOffline || r.Tone != model.ToneCrit || len(r.Gauges.Items) != 0 || r.Pods != nil {
		t.Errorf("%+v", r)
	}
	if r := byName["node-quiet"]; r.Status.Code != model.NodeStatusUnknown || r.Tone != model.ToneUnknown {
		t.Errorf("%+v", r)
	}
	// 没有声音的只有磁盘，是最后一次的
	if r := byName["vm-silent"]; len(r.Gauges.Items) != 1 || r.Gauges.Items[0].Value != 71 || r.Gauges.Items[0].Tone != model.ToneUnknown {
		t.Errorf("%+v", r.Gauges)
	}
	// 平时会关机的不算有事
	if r := byName["vm-off"]; r.Tone != model.ToneUnknown {
		t.Errorf("%+v", r)
	}
	if r := byName["node-a"]; r.TempC == nil || *r.TempC != 50 || len(r.Gauges.Items) != 3 || r.Pods == nil {
		t.Errorf("%+v", r)
	}
}
