package query

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"AtlHyper/atlhyper_master_v2/model"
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
	slices.SortStableFunc(out, func(a, b model.HomeApp) int {
		return cmp.Or(cmp.Compare(troubleRank(a.Tone), troubleRank(b.Tone)), cmp.Compare(notProduction(a), notProduction(b)), cmp.Compare(b.RPS, a.RPS), strings.Compare(a.App, b.App))
	})
	return out
}

func homeAppOf(b model.ServiceMapBox, nodes map[string]*model.ServiceMapNode) model.HomeApp {
	app := model.HomeApp{App: b.Title, Outside: b.Outside, EnvGroup: b.EnvGroup, Environments: b.Environments, Services: []model.HomeAppService{}, Entries: []string{}, Tone: model.ToneOK}
	own := map[string]*model.ServiceMapNode{} // 框里自己的服务；借来说明谁调谁的不算
	tiles := slices.Clone(b.Tiles)
	slices.SortStableFunc(tiles, func(x, y model.ServiceMapTile) int { return cmp.Compare(x.Column, y.Column) })
	for _, t := range tiles {
		n := nodes[t.NodeID]
		if n == nil || n.Kind != "service" || t.Guest {
			continue
		}
		own[t.Key] = n
		app.Services = append(app.Services, model.HomeAppService{Namespace: n.Namespace, Name: n.Name, Environment: n.Environment, Status: n.Status})
		switch n.Status.Tone {
		case model.ToneWarn, model.ToneCrit:
			app.Troubled++
			if troubleRank(n.Status.Tone) < troubleRank(app.Tone) {
				app.Tone = n.Status.Tone
			}
		case model.ToneUnknown:
			app.Unknown++
		}
	}
	if app.Troubled == 0 && app.Unknown == len(app.Services) {
		app.Tone = model.ToneUnknown
	}
	for _, n := range entryServices(b, tiles, own) {
		app.Entries = append(app.Entries, n.Name)
		app.RPS += n.RPS
		app.P95Ms = max(app.P95Ms, n.P95Ms)
	}
	app.RPS = apm.RoundRPS(app.RPS)
	return app
}

// entryServices 收外面请求的那几个：同一个应用里没有别的服务调它。互相调成一圈、一个都没有时取最忙的
func entryServices(b model.ServiceMapBox, tiles []model.ServiceMapTile, own map[string]*model.ServiceMapNode) []*model.ServiceMapNode {
	called := map[string]bool{}
	for _, l := range b.Links {
		if own[l.Source] != nil {
			called[l.Target] = true
		}
	}
	var out []*model.ServiceMapNode
	var busiest *model.ServiceMapNode
	for _, t := range tiles {
		n := own[t.Key]
		if n == nil {
			continue
		}
		if !called[t.Key] {
			out = append(out, n)
		}
		if busiest == nil || n.RPS > busiest.RPS {
			busiest = n
		}
	}
	if len(out) == 0 && busiest != nil {
		return []*model.ServiceMapNode{busiest}
	}
	return out
}

func notProduction(a model.HomeApp) int {
	if a.EnvGroup == apm.EnvGroupProduction {
		return 0
	}
	return 1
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
	out := model.HomeMachine{Name: r.Name, Outside: r.Outside, Status: r.Status, State: r.State, SilentSince: r.SilentSince}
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
			out.DiskPct = value
		}
	}
	return out
}
