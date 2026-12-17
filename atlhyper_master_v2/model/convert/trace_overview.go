package convert

import (
	"math"
	"sort"

	"AtlHyper/atlhyper_master_v2/callgraph"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// TraceOverview 链路页的四个数：service 为空时取请求最多的服务（这个时间窗里一个服务都没有时，service 为空串、各数为 0）；
// 指定的服务不在这个时间窗里时返回 nil。snap 用来认调用方记的对端（为 nil 时只有数据库与被调方记的边）
func TraceOverview(snap *cluster.ClusterSnapshot, services []apm.APMService, topo *apm.Topology, service string) *model.TraceOverview {
	if len(services) == 0 {
		if service != "" {
			return nil
		}
		return &model.TraceOverview{Services: []string{}}
	}
	ordered := append([]apm.APMService(nil), services...)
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
	out := &model.TraceOverview{Service: pick.Name, Namespace: pick.Namespace, Requests: pick.SpanCount, P95Ms: pick.P95Ms, Services: []string{}}
	if pick.SpanCount > 0 {
		out.ErrorPct = math.Round((1-pick.SuccessRate)*10000) / 100
	}
	for _, s := range ordered {
		out.Services = append(out.Services, s.Name)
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
