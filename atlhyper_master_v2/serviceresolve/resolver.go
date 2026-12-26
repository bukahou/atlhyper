// Package serviceresolve 在一份集群快照上做「服务 ↔ 工作负载」认定：服务名（链路里的、K8s Service 的）认到哪些 Pod、
// 哪个工作负载，K8s Service 对应哪个链路服务，Service 选中的后端，调用一侧的段调的是哪个服务，网关背后的工作负载。
// 只有主控用；快照本身（数据与取数）在 model_v3/cluster。
package serviceresolve

import (
	"sync"

	"AtlHyper/model_v3/cluster"
)

// Resolver 一份快照上的认定规则。只读快照，不改它；零成本包一层，按值传
type Resolver struct {
	*cluster.ClusterSnapshot
	// placements 各链路服务的落点，算过一次就留着（ForMany 给的）；nil = 每次现算
	placements func() tracedPlacementIndex
}

// Of 在这份快照上做认定
func Of(s *cluster.ClusterSnapshot) Resolver { return Resolver{ClusterSnapshot: s} }

// ForMany 在同一份快照上连着反查很多个服务时用（一条调用边查一次）：各链路服务的落点只在第一次用到时算一遍。
// 算一遍要把 Pod 与 ReplicaSet 按服务数各走一趟，每查一次都算的话，服务与 Pod 一多就占满一个核。
// 规则与结果和 Of 的一样；用的期间快照不能变
func (s Resolver) ForMany() Resolver {
	s.placements = sync.OnceValue(Of(s.ClusterSnapshot).tracedPlacements)
	return s
}
