package convert

import (
	"math"
	"sort"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
)

// TraceOverview 链路页的四个数：service 为空时取请求最多的服务（这个时间窗里一个服务都没有时，service 为空串、各数为 0）；
// 指定的服务不在这个时间窗里时返回 nil
func TraceOverview(services []apm.APMService, topo *apm.Topology, service string) *model.TraceOverview {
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
	if topo != nil {
		names := map[string]apm.TopologyNode{}
		for _, n := range topo.Nodes {
			names[n.Id] = n
		}
		id := pick.Namespace + "/" + pick.Name
		for _, e := range topo.Edges {
			if e.Source != id || e.TimeSharePct <= 0 {
				continue
			}
			if out.Slowest == nil || e.TimeSharePct > out.Slowest.SharePct {
				n := names[e.Target]
				name, typ := n.Name, n.Type
				if name == "" {
					name, typ = e.Target, "service"
				}
				out.Slowest = &model.TraceSegment{Name: name, Type: typ, SharePct: e.TimeSharePct}
			}
		}
	}
	return out
}
