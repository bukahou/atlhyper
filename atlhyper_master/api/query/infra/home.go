package infra

import (
	"context"

	servicesquery "AtlHyper/atlhyper_master/api/query/services"
	"AtlHyper/atlhyper_master/shared/model"
)

// HomeQuery 总览上「应用」「机器」两张表与节点页那张表（满足 service.QueryHome）：数与依赖图、节点页、机器页是同一份
type HomeQuery struct {
	Graph interface {
		GetServiceMap(ctx context.Context, clusterID string, win *model.APMWindow) (*model.ServiceMapView, error)
	}
	Nodes interface {
		ListNodeMetricsViews(ctx context.Context, clusterID string) ([]model.NodeMetricsView, error)
		NodesWithoutReadings(ctx context.Context, clusterID string) ([]model.UnreadNode, error)
		GetHardwareHealth(ctx context.Context, clusterID string) (*model.HardwareHealthResponse, error)
	}
	Outside interface {
		ListMachines(ctx context.Context, clusterID string) (*model.MachineList, error)
	}
}

// GetHomeApps 各应用现在怎样（最近几分钟，快照里的）；还没有快照时返回 (nil, nil)，没查到时 model.ErrSnapshotNotReady
func (q *HomeQuery) GetHomeApps(ctx context.Context, clusterID string) (*model.HomeApps, error) {
	m, err := q.Graph.GetServiceMap(ctx, clusterID, nil)
	if err != nil || m == nil {
		return nil, err
	}
	out := &model.HomeApps{Window: m.Window, Apps: servicesquery.HomeApps(m)}
	for _, a := range out.Apps {
		out.Fine += len(a.Services) - a.Troubled - a.Unknown
	}
	return out, nil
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
	out := model.HomeMachine{Name: r.Name, Outside: r.Outside, Status: r.Status, System: r.System, State: r.State, SilentSince: r.SilentSince,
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
