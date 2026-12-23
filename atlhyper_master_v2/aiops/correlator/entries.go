package correlator

import (
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/slo"
)

// entryServices 对外入口后面的服务（namespace/service），不重复：路由配置里写着的，加上最近有入口指标的。
// 只按指标认的话，从外面打不开、一个请求都没有时，正要用这层关系的时候它却没了。exists 说集群里有没有这个 Service
// （路由可以写着不存在的后端，不为它添一个对象）
func entryServices(snap *cluster.ClusterSnapshot, otel *cluster.OTelSnapshot, exists func(namespace, name string) bool) []string {
	var out []string
	seen := map[string]bool{}
	add := func(serviceKey string) {
		if serviceKey != "" && !seen[serviceKey] {
			seen[serviceKey] = true
			out = append(out, serviceKey)
		}
	}
	if otel != nil {
		for i := range otel.SLOIngress {
			add(otel.SLOIngress[i].ServiceKey)
		}
	}
	for _, route := range snap.EntryRoutes() {
		for _, backend := range route.Backends {
			if exists(slo.SplitServiceKey(backend)) {
				add(backend)
			}
		}
	}
	return out
}
