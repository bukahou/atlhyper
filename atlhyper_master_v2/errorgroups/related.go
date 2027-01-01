package errorgroups

import (
	"sort"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
)

// relatedOf 同一次失败在上下游各算一种：调用一侧（有对端）的「调 X 的 操作」与另一个服务自己收请求时的同名操作、同一类别对上，
// 两边互相标出。按操作名对，不查链路（不多一次按 TraceId 的查询）；调用一侧的操作名是内容级，只给有 traces.read 的人
func relatedOf(groups []apm.ErrorGroupStat) map[string][]model.ErrorRelation {
	type side struct {
		fp, service, namespace, env string
	}
	key := func(g *apm.ErrorGroupStat) string { return g.Operation + "\x00" + ClassOf(g.ErrorGroupKey) }
	servers := map[string][]side{}
	for i := range groups {
		g := &groups[i]
		if g.Peer == "" && g.Operation != "" {
			servers[key(g)] = append(servers[key(g)], side{Fingerprint(g.ErrorGroupKey), g.Service, g.Namespace, g.Environment})
		}
	}
	out := map[string][]model.ErrorRelation{}
	for i := range groups {
		g := &groups[i]
		if g.Peer == "" || g.Operation == "" {
			continue
		}
		caller := Fingerprint(g.ErrorGroupKey)
		for _, s := range servers[key(g)] {
			// 两边都报了环境而不同：不是同一次失败（同名操作在另一个环境里）
			if s.service == g.Service || s.env != "" && g.Environment != "" && s.env != g.Environment {
				continue
			}
			out[caller] = append(out[caller], model.ErrorRelation{Fingerprint: s.fp, Service: s.service, Namespace: s.namespace, Direction: model.ErrorRelatedDownstream})
			out[s.fp] = append(out[s.fp], model.ErrorRelation{Fingerprint: caller, Service: g.Service, Namespace: g.Namespace, Direction: model.ErrorRelatedUpstream})
		}
	}
	for fp := range out {
		sort.Slice(out[fp], func(i, j int) bool { return out[fp][i].Service < out[fp][j].Service })
	}
	return out
}

// relatedFor 一种错误的关联；没有时为空数组（不是 null）
func relatedFor(rel map[string][]model.ErrorRelation, fp string) []model.ErrorRelation {
	if r := rel[fp]; r != nil {
		return r
	}
	return []model.ErrorRelation{}
}
