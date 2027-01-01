package query

import (
	"slices"
	"time"

	"AtlHyper/atlhyper_master/services/callgraph"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// serviceApps 清单按应用与环境分块，分法与依赖图的框一样；rows 已按影响排好，块里照这个先后。
// 谁收外面的请求看最近几分钟的调用关系（快照里的），所选时段再长也不为它另查一遍
func serviceApps(snap *cluster.ClusterSnapshot, rows []model.ServiceRow, series map[apm.ServiceRef]*cluster.APMServiceTimeSeries) []model.ServiceApp {
	refs := make([]apm.ServiceRef, len(rows))
	for i := range rows {
		refs[i] = apm.ServiceRef{Namespace: rows[i].Namespace, Name: rows[i].Name, Environment: rows[i].Environment}
	}
	ids := identitiesOf(snap, refs, nil)
	in := map[boxAt][]int{}
	order := []boxAt{}
	for i, ref := range refs {
		at := boxOf(ids[ref])
		if in[at] == nil {
			order = append(order, at)
		}
		in[at] = append(in[at], i)
	}
	calls := callgraph.Build(snap, snap.OTel.APMTopology).Edges
	out := []model.ServiceApp{}
	var singles []int
	for _, at := range order {
		if len(in[at]) == 1 {
			singles = append(singles, in[at]...)
			continue
		}
		out = append(out, serviceAppOf(at, rows, refs, in[at], calls, series))
	}
	slices.SortStableFunc(out, func(a, b model.ServiceApp) int { return compareApps(rankOfApp(a), rankOfApp(b)) })
	if len(singles) == 0 {
		return out
	}
	slices.Sort(singles)
	block := appBlock(rows, singles)
	block.Singles = true
	// 里面有出问题的：排到同样要紧的应用后面，没有问题的应用前面
	at := slices.IndexFunc(out, func(a model.ServiceApp) bool { return troubleRank(a.Tone) > troubleRank(block.Tone) })
	if at < 0 {
		at = len(out)
	}
	return slices.Insert(out, at, block)
}

func rankOfApp(a model.ServiceApp) appRank {
	return appRank{tone: a.Tone, envGroup: a.EnvGroup, rps: a.Total.RPS, app: a.App}
}

// appBlock 一块里的服务与好不好；picked 是第几行
func appBlock(rows []model.ServiceRow, picked []int) model.ServiceApp {
	out := model.ServiceApp{Environments: []string{}, Namespaces: []string{}, Services: make([]model.ServiceRow, 0, len(picked))}
	tones := make([]model.Tone, 0, len(picked))
	for _, i := range picked {
		out.Services = append(out.Services, rows[i])
		tones = append(tones, rows[i].Status.Tone)
		if !slices.Contains(out.Environments, rows[i].Environment) {
			out.Environments = append(out.Environments, rows[i].Environment)
		}
		if !slices.Contains(out.Namespaces, rows[i].Namespace) {
			out.Namespaces = append(out.Namespaces, rows[i].Namespace)
		}
	}
	slices.Sort(out.Environments)
	slices.Sort(out.Namespaces)
	out.Tone, out.Troubled, out.Unknown = healthOf(tones)
	return out
}

func serviceAppOf(at boxAt, rows []model.ServiceRow, refs []apm.ServiceRef, picked []int, calls []callgraph.Edge, series map[apm.ServiceRef]*cluster.APMServiceTimeSeries) model.ServiceApp {
	out := appBlock(rows, picked)
	out.App, out.Outside, out.EnvGroup = at.app, at.outside, at.envGroup
	members, node := make([]appMember, len(picked)), map[string]int{}
	for i, row := range picked {
		members[i].rps = rows[row].RPS
		node[apm.ServiceNodeID(refs[row].Namespace, refs[row].Name, refs[row].Environment)] = i
	}
	for _, e := range calls {
		_, inside := node[e.Source]
		if target, ok := node[e.Target]; ok && inside && e.Source != e.Target {
			members[target].called = true
		}
	}
	total, failed := &model.ServiceAppTotal{Entries: []string{}}, 0.0
	var curves []*cluster.APMServiceTimeSeries
	for _, i := range receivers(members) {
		row := &rows[picked[i]]
		total.Entries = append(total.Entries, row.Name)
		total.RPS += row.RPS
		total.P95Ms = max(total.P95Ms, row.P95Ms)
		failed += row.RPS * row.ErrorPct
		curves = append(curves, series[refs[picked[i]]])
	}
	if total.RPS > 0 {
		total.ErrorPct = round2(failed / total.RPS)
	}
	total.RPS, total.Series = apm.RoundRPS(total.RPS), addedRPS(curves)
	out.Total = total
	return out
}

// addedRPS 几条曲线同一刻的每秒请求加起来；某一刻缺的不算
func addedRPS(curves []*cluster.APMServiceTimeSeries) []float64 {
	sum := map[time.Time]float64{}
	for _, c := range curves {
		if c == nil {
			continue
		}
		for _, p := range c.Points {
			sum[p.Timestamp.UTC()] += p.RPS
		}
	}
	at := make([]time.Time, 0, len(sum))
	for t := range sum {
		at = append(at, t)
	}
	slices.SortFunc(at, time.Time.Compare)
	out := make([]float64, 0, seriesPoints)
	for _, t := range at[max(0, len(at)-seriesPoints):] {
		out = append(out, apm.RoundRPS(sum[t]))
	}
	return out
}
