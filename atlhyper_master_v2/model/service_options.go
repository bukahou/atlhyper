package model

import (
	"sort"

	"AtlHyper/atlhyper_master_v2/serviceresolve"
	"AtlHyper/model_v3/cluster"
)

// ServiceOptionsOf 选一个服务时的选项（告警条件「看哪个服务」、设置 · GitHub 登记服务）：链路里现在的服务，加最近一小时曲线里
// 还有、现在没请求的；工作负载按 serviceresolve.Resolver.ResolveService 认（与服务列表、依赖图同一个规则）。
// 一个服务有两个以上环境时带上环境选项（可以只对其中一个；只有一个环境时不给，页面不出现环境选择）
func ServiceOptionsOf(snap *cluster.ClusterSnapshot) []ConditionServiceOption {
	out := []ConditionServiceOption{}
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
			out = append(out, ConditionServiceOption{Namespace: namespace, Name: name, Workload: serviceresolve.Of(snap).ResolveService(namespace, name).WorkloadKey(), Environments: []string{}})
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
		for _, f := range EnvironmentFacetsOf(envs[k]) {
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
