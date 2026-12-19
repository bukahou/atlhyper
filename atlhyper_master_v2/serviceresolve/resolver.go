// Package serviceresolve 在一份集群快照上做「服务 ↔ 工作负载」认定：服务名（链路里的、K8s Service 的）认到哪些 Pod、
// 哪个工作负载，K8s Service 对应哪个链路服务，Service 选中的后端，调用一侧的段调的是哪个服务，网关背后的工作负载。
// 只有主控用；快照本身（数据与取数）在 model_v3/cluster。
package serviceresolve

import "AtlHyper/model_v3/cluster"

// Resolver 一份快照上的认定规则。只读快照，不改它；零成本包一层，按值传
type Resolver struct {
	*cluster.ClusterSnapshot
}

// Of 在这份快照上做认定
func Of(s *cluster.ClusterSnapshot) Resolver { return Resolver{s} }
