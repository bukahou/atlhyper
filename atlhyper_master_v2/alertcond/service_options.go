package alertcond

import (
	"sort"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

// serviceOptions 「看哪个服务」的选项：链路里现在的服务，加最近一小时曲线里还有、现在没请求的（与 serviceReadings
// 认得出的范围相同）；工作负载按 ClusterSnapshot.ResolveService 认（与服务列表、依赖图同一个规则）
func serviceOptions(snap *cluster.ClusterSnapshot) []model.ConditionServiceOption {
	out := []model.ConditionServiceOption{}
	if snap == nil || snap.OTel == nil {
		return out
	}
	seen := map[string]bool{}
	add := func(namespace, name string) {
		if name == "" || seen[namespace+"/"+name] {
			return
		}
		seen[namespace+"/"+name] = true
		out = append(out, model.ConditionServiceOption{Namespace: namespace, Name: name, Workload: snap.ResolveService(namespace, name).WorkloadKey()})
	}
	for _, s := range snap.OTel.APMServices {
		add(s.Namespace, s.Name)
	}
	for _, ts := range snap.OTel.APMTimeSeries {
		if len(ts.Points) > 0 {
			add(ts.Namespace, ts.ServiceName)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Namespace != out[j].Namespace {
			return out[i].Namespace < out[j].Namespace
		}
		return out[i].Name < out[j].Name
	})
	return out
}
