package alertcond

import (
	"sort"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

// serviceOptions 「看哪个服务」的选项：链路里现在的服务，加最近一小时曲线里还有、现在没请求的（与 serviceReadings
// 认得出的范围相同）；工作负载按 ClusterSnapshot.ResolveService 认（与服务列表、依赖图同一个规则）。
// 一个服务有两个以上环境时带上环境选项（条件可以只盯其中一个；只有一个环境时不给，页面不出现环境选择）
func serviceOptions(snap *cluster.ClusterSnapshot) []model.ConditionServiceOption {
	out := []model.ConditionServiceOption{}
	if snap == nil || snap.OTel == nil {
		return out
	}
	index := map[string]int{}
	envs := map[string]map[string]int{}
	add := func(namespace, name, env string) {
		if name == "" {
			return
		}
		k := namespace + "/" + name
		if _, ok := index[k]; !ok {
			index[k] = len(out)
			envs[k] = map[string]int{}
			out = append(out, model.ConditionServiceOption{Namespace: namespace, Name: name, Workload: snap.ResolveService(namespace, name).WorkloadKey(), Environments: []string{}})
		}
		envs[k][env]++
	}
	for _, s := range snap.OTel.APMServices {
		add(s.Namespace, s.Name, s.Environment)
	}
	for _, ts := range snap.OTel.APMTimeSeries {
		if len(ts.Points) > 0 {
			add(ts.Namespace, ts.ServiceName, ts.Environment)
		}
	}
	for k, i := range index {
		if len(envs[k]) < 2 {
			continue
		}
		for _, f := range model.EnvironmentFacetsOf(envs[k]) {
			out[i].Environments = append(out[i].Environments, f.Name)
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
