package query

import (
	"cmp"
	"context"
	"slices"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
)

// HomeQuery 总览上「应用」「机器」两张表与节点页那张表（满足 service.QueryHome）：数与依赖图、节点页、机器页是同一份
type HomeQuery struct {
	graph interface {
		GetServiceMap(ctx context.Context, clusterID string, win *model.APMWindow) (*model.ServiceMapView, error)
	}
	nodes interface {
		ListNodeMetricsViews(ctx context.Context, clusterID string) ([]model.NodeMetricsView, error)
		NodesWithoutReadings(ctx context.Context, clusterID string) ([]model.UnreadNode, error)
		GetHardwareHealth(ctx context.Context, clusterID string) (*model.HardwareHealthResponse, error)
	}
	outside interface {
		ListMachines(ctx context.Context, clusterID string) (*model.MachineList, error)
	}
}

// GetHomeApps 各应用现在怎样（最近几分钟，快照里的）；还没有快照时返回 (nil, nil)，没查到时 model.ErrSnapshotNotReady
func (q *HomeQuery) GetHomeApps(ctx context.Context, clusterID string) (*model.HomeApps, error) {
	m, err := q.graph.GetServiceMap(ctx, clusterID, nil)
	if err != nil || m == nil {
		return nil, err
	}
	out := &model.HomeApps{Window: m.Window, Apps: homeApps(m)}
	for _, a := range out.Apps {
		out.Fine += len(a.Services) - a.Troubled - a.Unknown
	}
	return out, nil
}

// homeApps 依赖图上的一个框一行
func homeApps(m *model.ServiceMapView) []model.HomeApp {
	nodes := make(map[string]*model.ServiceMapNode, len(m.Nodes))
	for i := range m.Nodes {
		nodes[m.Nodes[i].ID] = &m.Nodes[i]
	}
	out := []model.HomeApp{}
	for _, b := range m.Boxes {
		if app := homeAppOf(b, nodes); len(app.Services) > 0 {
			out = append(out, app)
		}
	}
	rank := func(a model.HomeApp) appRank {
		return appRank{tone: a.Tone, envGroup: a.EnvGroup, rps: a.RPS, app: a.App}
	}
	slices.SortStableFunc(out, func(a, b model.HomeApp) int { return compareApps(rank(a), rank(b)) })
	return out
}

func homeAppOf(b model.ServiceMapBox, nodes map[string]*model.ServiceMapNode) model.HomeApp {
	app := model.HomeApp{App: b.Title, Outside: b.Outside, EnvGroup: b.EnvGroup, Environments: b.Environments, Services: []model.HomeAppService{}, Entries: []string{}}
	tiles := slices.Clone(b.Tiles)
	slices.SortStableFunc(tiles, func(x, y model.ServiceMapTile) int { return cmp.Compare(x.Column, y.Column) })
	var own []*model.ServiceMapNode // 框里自己的服务；借来说明谁调谁的不算
	at := map[string]int{}
	var tones []model.Tone
	for _, t := range tiles {
		n := nodes[t.NodeID]
		if n == nil || n.Kind != "service" || t.Guest {
			continue
		}
		at[t.Key] = len(own)
		own, tones = append(own, n), append(tones, n.Status.Tone)
		app.Services = append(app.Services, model.HomeAppService{Namespace: n.Namespace, Name: n.Name, Environment: n.Environment, Status: n.Status})
	}
	app.Tone, app.Troubled, app.Unknown = healthOf(tones)
	members := make([]appMember, len(own))
	for i, n := range own {
		members[i].rps = n.RPS
	}
	for _, l := range b.Links {
		_, inside := at[l.Source]
		if target, ok := at[l.Target]; ok && inside && l.Source != l.Target {
			members[target].called = true
		}
	}
	for _, i := range receivers(members) {
		app.Entries = append(app.Entries, own[i].Name)
		app.RPS += own[i].RPS
		app.P95Ms = max(app.P95Ms, own[i].P95Ms)
	}
	app.RPS = apm.RoundRPS(app.RPS)
	return app
}

// GetHomeMachines 总览上的机器：与节点页那张表同一份，登记了还没装上的不列；一台都列不出时 model.ErrSnapshotNotReady
func (q *HomeQuery) GetHomeMachines(ctx context.Context, clusterID string) (*model.HomeMachines, error) {
	rows, err := q.ListMachineRows(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	out := &model.HomeMachines{Machines: []model.HomeMachine{}, NodesMissing: rows.NodesMissing}
	for i := range rows.Rows {
		if r := &rows.Rows[i]; r.State != model.MachineWaiting {
			out.Machines = append(out.Machines, homeMachine(r))
		}
	}
	if out.NodesMissing && len(out.Machines) == 0 {
		return nil, model.ErrSnapshotNotReady
	}
	return out, nil
}

// homeMachine 该有声音而没有的标黄；平时就会关机的不标
func homeMachine(r *model.MachineRow) model.HomeMachine {
	out := model.HomeMachine{Name: r.Name, Outside: r.Outside, Status: r.Status, State: r.State, SilentSince: r.SilentSince,
		DiskTone: model.ToneUnknown, NamedVolume: r.NamedVolume, Health: r.Health}
	if r.State == model.MachineSilent {
		out.Status.Tone = model.ToneWarn
	}
	for _, a := range r.Gauges.Absent {
		out.CPUPending = out.CPUPending || a.Key == model.GaugeCPU && a.Reason == model.GaugeAbsentPending
	}
	for i := range r.Gauges.Items {
		value := &r.Gauges.Items[i].Value
		switch r.Gauges.Items[i].Key {
		case model.GaugeCPU:
			out.CPUPct = value
		case model.GaugeMemory:
			out.MemoryPct = value
		case model.GaugeDisk:
			out.DiskPct, out.DiskTone = value, r.Gauges.Items[i].Tone
		}
	}
	return out
}
