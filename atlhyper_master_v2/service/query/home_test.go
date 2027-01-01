package query

import (
	"context"
	"errors"
	"slices"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/metrics"
)

type homeStub struct {
	unread   []model.UnreadNode
	issues   []model.HardwareIssue
	graph    *model.ServiceMapView
	nodes    []model.NodeMetricsView
	nodesErr error
	outside  []model.MachineView
}

func (s homeStub) GetServiceMap(context.Context, string, *model.APMWindow) (*model.ServiceMapView, error) {
	return s.graph, nil
}
func (s homeStub) ListNodeMetricsViews(context.Context, string) ([]model.NodeMetricsView, error) {
	return s.nodes, s.nodesErr
}
func (s homeStub) NodesWithoutReadings(context.Context, string) ([]model.UnreadNode, error) {
	return s.unread, nil
}
func (s homeStub) GetHardwareHealth(context.Context, string) (*model.HardwareHealthResponse, error) {
	return &model.HardwareHealthResponse{Checks: 5, Issues: s.issues, Machines: model.HardwareFindings{Checks: 3, Issues: s.issues}}, nil
}
func (s homeStub) ListMachines(context.Context, string) (*model.MachineList, error) {
	return &model.MachineList{Machines: s.outside}, nil
}

func appNames(v *model.HomeApps) []string {
	out := []string{}
	for _, a := range v.Apps {
		out = append(out, a.App+"@"+a.EnvGroup)
	}
	return out
}

// 一个应用在一组环境里一行：正式的在前；有问题的最前，不管是哪个环境的
func TestHomeApps_Order(t *testing.T) {
	calm, _ := (&HomeQuery{graph: homeStub{graph: fixtureViews(t, false).graph}}).GetHomeApps(context.Background(), "c1")
	names := appNames(calm)
	if at := slices.IndexFunc(calm.Apps, func(a model.HomeApp) bool { return a.EnvGroup != "production" }); at < 0 || slices.ContainsFunc(calm.Apps[at:], func(a model.HomeApp) bool { return a.EnvGroup == "production" }) {
		t.Errorf("正式的不在前：%v", names)
	}
	if !slices.Contains(names, "shop@production") || !slices.Contains(names, "shop@dev") {
		t.Errorf("正式与开发要各一行：%v", names)
	}
	trouble, _ := (&HomeQuery{graph: homeStub{graph: fixtureViews(t, true).graph}}).GetHomeApps(context.Background(), "c1")
	if trouble.Fine == 0 || trouble.Fine >= calm.Fine {
		t.Errorf("正常的几个：%d，出事之前 %d", trouble.Fine, calm.Fine)
	}
	if first := trouble.Apps[0]; first.EnvGroup == "production" || first.Troubled == 0 || first.Tone == model.ToneOK {
		t.Errorf("开发里有问题的不在最前：%v %+v", appNames(trouble), first)
	}
}

// 每秒请求与 P95 只算从外面进来的：网关收的，不把它再调别人的加进去
func TestHomeApps_CountsWhatComesIn(t *testing.T) {
	v, _ := (&HomeQuery{graph: homeStub{graph: fixtureViews(t, false).graph}}).GetHomeApps(context.Background(), "c1")
	at := slices.IndexFunc(v.Apps, func(a model.HomeApp) bool { return a.App == "shop" && a.EnvGroup == "dev" })
	shop := v.Apps[at]
	if shop.RPS != 3.4 || shop.P95Ms != 69 || !slices.Equal(shop.Entries, []string{"shop-gateway-dev"}) || len(shop.Services) != 7 || shop.Services[0].Name != "shop-gateway-dev" {
		t.Errorf("%+v", shop)
	}
}

// 互相调成一圈、分不出谁收外面的：取最忙的那个；全都还说不准的不写成正常
func TestHomeApps_Loop(t *testing.T) {
	node := func(id string, rps float64) model.ServiceMapNode {
		return model.ServiceMapNode{ID: id, Kind: "service", Name: id, RPS: rps, P95Ms: rps * 10, Status: model.ViewStatus{Tone: model.ToneUnknown}}
	}
	m := &model.ServiceMapView{Nodes: []model.ServiceMapNode{node("a", 1), node("b", 4), node("guest", 9), {ID: "db", Kind: "database", RPS: 50}},
		Boxes: []model.ServiceMapBox{{Title: "ring", EnvGroup: "production", Tiles: []model.ServiceMapTile{{Key: "a", NodeID: "a"}, {Key: "b", NodeID: "b"}, {Key: "guest", NodeID: "guest", Guest: true}, {Key: "db", NodeID: "db"}},
			Links: []model.ServiceMapBoxed{{Source: "a", Target: "b"}, {Source: "b", Target: "a"}, {Source: "a", Target: "db"}}},
			{Title: "only-db", Tiles: []model.ServiceMapTile{{Key: "db", NodeID: "db"}}}}}
	apps := homeApps(m)
	if len(apps) != 1 || apps[0].RPS != 4 || apps[0].P95Ms != 40 || len(apps[0].Services) != 2 || apps[0].Tone != model.ToneUnknown || apps[0].Unknown != 2 {
		t.Errorf("%+v", apps)
	}
}

func TestHomeMachines(t *testing.T) {
	i, cpu, since := 0, 9.0, "2026-12-30T00:00:00Z"
	node := func(name string, tone model.Tone) model.NodeMetricsView {
		return model.NodeMetricsView{NodeMetrics: metrics.NodeMetrics{NodeName: name, CPU: metrics.NodeCPU{UsagePct: 12}, Memory: metrics.NodeMemory{UsagePct: 40}, Disks: []metrics.NodeDisk{{UsagePct: 30, MountPoint: "/"}}}, PrimaryDiskIndex: &i, Levels: model.NodeLevels{Disks: []model.NodeDiskLevels{{Usage: model.HardwareGood}}}, Status: model.ViewStatus{Tone: tone}}
	}
	fresh := node("node-3", model.ToneOK)
	fresh.Pending, fresh.Unavailable = []string{metrics.SectionCPU}, []string{metrics.SectionDisks}
	s := homeStub{nodes: []model.NodeMetricsView{node("node-2", model.ToneWarn), fresh, node("node-1", model.ToneOK)}, outside: []model.MachineView{
		{Name: "edge-1", State: model.MachineOK, CPUPct: &cpu, Status: model.ViewStatus{Tone: model.ToneOK}},
		{Name: "gone", State: model.MachineSilent, SilentSince: &since, Status: model.ViewStatus{Tone: model.ToneUnknown}},
		{Name: "laptop", State: model.MachineOff, SilentSince: &since, Status: model.ViewStatus{Tone: model.ToneUnknown}},
		{Name: "not-yet", State: model.MachineWaiting},
	}}
	out, err := (&HomeQuery{nodes: s, outside: s}).GetHomeMachines(context.Background(), "c1")
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, m := range out.Machines {
		names = append(names, m.Name)
	}
	if want := []string{"gone", "node-2", "node-1", "node-3", "edge-1", "laptop"}; !slices.Equal(names, want) {
		t.Errorf("先后 %v，要 %v", names, want)
	}
	if m := out.Machines[3]; !m.CPUPending || m.CPUPct != nil || m.DiskPct != nil || *m.MemoryPct != 40 {
		t.Errorf("没有读数的不能写 0：%+v", m)
	}
	// 节点的指标没取到：外面的机器照列，并说明没取到
	s.nodes, s.nodesErr = nil, model.ErrSnapshotNotReady
	if out, err = (&HomeQuery{nodes: s, outside: s}).GetHomeMachines(context.Background(), "c1"); err != nil || !out.NodesMissing || len(out.Machines) != 3 {
		t.Errorf("%+v %v", out, err)
	}
	// 一台都列不出：说还没有数据，不说节点没取到
	if _, err = (&HomeQuery{nodes: s, outside: homeStub{}}).GetHomeMachines(context.Background(), "c1"); !errors.Is(err, model.ErrSnapshotNotReady) {
		t.Errorf("还没报上来：%v", err)
	}
	s.nodesErr = errors.New("db")
	if _, err = (&HomeQuery{nodes: s, outside: s}).GetHomeMachines(context.Background(), "c1"); err == nil {
		t.Error("读失败要报出来")
	}
}
