package convert

import (
	"math"
	"sort"

	"AtlHyper/atlhyper_master_v2/callgraph"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// errorPercent 出错的占比 → 百分数，两位小数；有但不到半个 0.01% 的留两位有效数字，不取整成 0（那样会说成一条都没错）
func errorPercent(ratio float64) float64 {
	pct := math.Round(ratio*10000) / 100
	if pct != 0 || ratio < 1e-12 { // 从成功率减出来的，留一点浮点误差
		return pct
	}
	scale := math.Pow(10, 1-math.Floor(math.Log10(ratio*100)))
	return math.Round(ratio*100*scale) / scale
}

func otelOf(snap *cluster.ClusterSnapshot) *cluster.OTelSnapshot {
	if snap == nil {
		return nil
	}
	return snap.OTel
}

// TraceOverview 链路页的四个数：service 为空时取请求最多的服务（这个时间窗里一个服务都没有时，service 为空串、各数为 0）；
// 指定的服务不在这个时间窗里时返回 nil。snap 用来认调用方记的对端（为 nil 时只有数据库与被调方记的边）
func TraceOverview(snap *cluster.ClusterSnapshot, services []apm.APMService, topo *apm.Topology, service string, scope apm.ServiceScope) *model.TraceOverview {
	envCount := map[string]int{}
	ordered := make([]apm.APMService, 0, len(services))
	for _, s := range services {
		envCount[s.Environment]++
		if scope.Matches(s.Namespace, s.Environment) {
			ordered = append(ordered, s)
		}
	}
	envs := model.EnvironmentFacetsOf(envCount)
	if len(ordered) == 0 {
		if service != "" {
			return nil
		}
		return &model.TraceOverview{Services: []string{}, Environments: envs}
	}
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].SpanCount > ordered[j].SpanCount })
	pick := &ordered[0]
	if service != "" {
		pick = nil
		for i := range ordered {
			if ordered[i].Name == service {
				pick = &ordered[i]
				break
			}
		}
		if pick == nil {
			return nil
		}
	}
	out := &model.TraceOverview{Service: pick.Name, Namespace: pick.Namespace, Environment: pick.Environment, Requests: pick.EstimatedRequests(), P95Ms: pick.P95Ms, Sampling: model.MeteredIndexOf(otelOf(snap)).SamplingOf(pick),
		Services: []string{}, Environments: envs}
	if pick.SpanCount > 0 {
		out.ErrorPct = errorPercent(1 - pick.SuccessRate)
	}
	listed := map[string]bool{}
	for _, s := range ordered {
		if !listed[s.Name] { // 同名服务几个命名空间 / 环境时下拉里只出现一次
			listed[s.Name] = true
			out.Services = append(out.Services, s.Name)
		}
	}
	// 最花时间的下游：读合成的调用边（与服务详情、依赖图同一处 callgraph，调用方记的为准）
	id := apm.ServiceNodeID(pick.Namespace, pick.Name, pick.Environment)
	for _, e := range callgraph.Build(snap, topo).Edges {
		if e.Source != id || e.TimeSharePct <= 0 {
			continue
		}
		if out.Slowest == nil || e.TimeSharePct > out.Slowest.SharePct {
			typ := "service"
			if e.Kind == callgraph.KindDatabase {
				typ = "database"
			}
			out.Slowest = &model.TraceSegment{Name: e.TargetName, Type: typ, SharePct: e.TimeSharePct}
		}
	}
	return out
}
