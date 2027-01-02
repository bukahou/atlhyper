package infra

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"

	servicesquery "AtlHyper/atlhyper_master/api/query/services"
	"AtlHyper/atlhyper_master/shared/model"
)

// NodesWithoutReadings K8s 里有、这一轮却没有读数的节点：连不上的、上面的 Agent 没有送到的
func (q *OTelQuery) NodesWithoutReadings(_ context.Context, clusterID string) ([]model.UnreadNode, error) {
	snap, err := q.store.GetSnapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	read := map[string]bool{}
	for _, r := range nodeReadings(snap) {
		read[r.NodeName] = true
	}
	var out []model.UnreadNode
	for i := range snap.Nodes {
		if n := &snap.Nodes[i]; !read[n.GetName()] {
			out = append(out, model.UnreadNode{Name: n.GetName(), Role: nodeRole(n), Ready: n.IsReady()})
		}
	}
	return out, nil
}

// ListMachineRows K8s 节点与不在 K8s 里的机器放一张表：有事的在前，其余节点在前、按名字排。
// 节点的指标没取到时照列外面的机器并标出来
func (q *HomeQuery) ListMachineRows(ctx context.Context, clusterID string) (*model.MachineRows, error) {
	out := &model.MachineRows{Rows: []model.MachineRow{}}
	nodes, err := q.Nodes.ListNodeMetricsViews(ctx, clusterID)
	if errors.Is(err, model.ErrSnapshotNotReady) {
		out.NodesMissing = true
	} else if err != nil {
		return nil, err
	}
	health, err := q.Nodes.GetHardwareHealth(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	out.HardwareChecks = health.Checks + health.Machines.Checks
	for i := range nodes {
		out.Rows = append(out.Rows, nodeRow(&nodes[i], health.Issues))
	}
	if !out.NodesMissing {
		unread, err := q.Nodes.NodesWithoutReadings(ctx, clusterID)
		if err != nil {
			return nil, err
		}
		for _, n := range unread {
			out.Rows = append(out.Rows, unreadRow(n))
		}
	}
	byName := func(a, b model.MachineRow) int { return strings.Compare(a.Name, b.Name) }
	slices.SortStableFunc(out.Rows, byName)
	list, err := q.Outside.ListMachines(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	for i := range list.Machines {
		out.Rows = append(out.Rows, outsideRow(&list.Machines[i], health.Machines.Issues))
	}
	for i := range out.Rows {
		out.Rows[i].Tone = rowTone(&out.Rows[i])
		if servicesquery.TroubleRank(out.Rows[i].Tone) < servicesquery.TroubleRank(model.ToneOK) {
			out.Troubled++
		}
	}
	slices.SortStableFunc(out.Rows, func(a, b model.MachineRow) int { return cmp.Compare(rowRank(&a), rowRank(&b)) })
	return out, nil
}

// rowRank 有事的在前；登记了还没装上的排最后
func rowRank(r *model.MachineRow) int {
	if r.State == model.MachineWaiting {
		return servicesquery.TroubleRank(model.ToneOK) + 1
	}
	return servicesquery.TroubleRank(r.Tone)
}

func nodeRow(n *model.NodeMetricsView, issues []model.HardwareIssue) model.MachineRow {
	row := newMachineRow(n.NodeName, n.Status, issues)
	row.Role, row.Pods = n.Role, &n.Pods
	readRow(&row, n)
	return row
}

func unreadRow(n model.UnreadNode) model.MachineRow {
	row := newMachineRow(n.Name, model.ViewStatus{Tone: model.ToneUnknown, Code: model.NodeStatusUnknown}, nil)
	row.Role = n.Role
	if !n.Ready {
		row.Status = model.ViewStatus{Tone: model.ToneCrit, Code: model.NodeStatusOffline}
	}
	return row
}

// outsideRow 没有声音的只有磁盘：最后一次的，不判好不好
func outsideRow(m *model.MachineView, issues []model.HardwareIssue) model.MachineRow {
	row := newMachineRow(m.Name, m.Status, issues)
	row.Outside, row.State, row.SilentSince, row.LastSeenAt = true, m.State, m.SilentSince, m.LastSeenAt
	row.Scripts, row.Containers, row.Docker = m.Scripts, m.Containers, m.Docker
	if m.Reading != nil {
		readRow(&row, m.Reading)
	} else if m.DiskPct != nil {
		row.Gauges.Items = append(row.Gauges.Items, model.NodeGauge{Key: model.GaugeDisk, Value: round1(*m.DiskPct), Fill: share(*m.DiskPct, 100), Tone: model.ToneUnknown})
	}
	return row
}

func newMachineRow(name string, status model.ViewStatus, issues []model.HardwareIssue) model.MachineRow {
	row := model.MachineRow{Name: name, Status: status, System: []model.ViewStatus{}, Issues: []model.HardwareIssue{}, Gauges: model.NodeGauges{Items: []model.NodeGauge{}, Absent: []model.NodeGaugeAbsent{}}}
	for _, is := range issues {
		if is.NodeName == name {
			row.Issues = append(row.Issues, is)
		}
	}
	return row
}

// readRow 有读数的补上用量、温度、网卡，与要点名的那块盘
func readRow(row *model.MachineRow, v *model.NodeMetricsView) {
	all := nodeGauges(v, nil)
	for _, g := range all.Items {
		switch g.Key {
		case model.GaugeTemp:
			row.TempC = &g.Value
			continue
		case model.GaugeCPU, model.GaugeMemory, model.GaugeDisk:
		default:
			continue
		}
		row.Gauges.Items = append(row.Gauges.Items, g)
	}
	for _, a := range all.Absent {
		if a.Key == model.GaugeCPU || a.Key == model.GaugeMemory || a.Key == model.GaugeDisk {
			row.Gauges.Absent = append(row.Gauges.Absent, a)
		}
	}
	row.Health, row.System = v.Health.Worst, v.SystemTroubles()
	if i := v.NamedVolume; i != nil {
		row.NamedVolume = &v.Volumes[*i]
	}
	row.NIC = &model.MachineRowNIC{State: v.NIC.State, Tone: v.NIC.Tone, Drops: v.NIC.Drops}
}

// rowTone 一台上最要紧的一样：没有声音、状态、连接跟踪表与对时、硬件、网卡、脚本、容器。CPU 一时高不算
func rowTone(r *model.MachineRow) model.Tone {
	if r.State == model.MachineSilent {
		return model.ToneCrit
	}
	if r.Outside && r.State != model.MachineOK {
		return model.ToneUnknown
	}
	tones := []model.Tone{r.Status.Tone}
	for _, s := range r.System {
		tones = append(tones, s.Tone)
	}
	for _, is := range r.Issues {
		tones = append(tones, model.ToneOfLevel(is.Status))
	}
	if r.Health != nil {
		tones = append(tones, r.Health.Finding.Tone)
	}
	if r.NIC != nil {
		tones = append(tones, r.NIC.Tone)
	}
	if c := r.Scripts; c != nil && c.Failed > 0 {
		tones = append(tones, model.ToneCrit)
	} else if c != nil && c.Late > 0 {
		tones = append(tones, model.ToneWarn)
	}
	if c := r.Containers; r.Docker == model.MachineDockerGone || c != nil && c.Alerting > 0 {
		tones = append(tones, model.ToneWarn)
	}
	worst := r.Status.Tone
	for _, t := range tones {
		if servicesquery.TroubleRank(t) < servicesquery.TroubleRank(worst) {
			worst = t
		}
	}
	return worst
}
