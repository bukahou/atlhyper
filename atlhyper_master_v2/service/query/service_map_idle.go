// atlhyper_master_v2/service/query/service_map_idle.go
// 依赖图上「最近没调用」的线：按 AIOps 依赖图里调用边的标记（超过 aiops.CallsIdleAfter 没见到的不参与风险传播）
package query

import (
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// idleAfterSeconds 图例里「多久没调用」的那个数（aiops.CallsIdleAfter）
const idleAfterSeconds = int(aiops.CallsIdleAfter / time.Second)

// markIdleCalls 两端都是服务的线：AIOps 依赖图里这条调用标了最近没调用时标 idle。时间窗长于查询窗口时才会出现
// （窗口里有过调用、最近没有）。方块按引擎的实体键认（与服务状态同一条：serviceEntityKey）；未标环境的方块对不上时再按这一轮的环境认
func markIdleCalls(m *model.ServiceMapView, snap *cluster.ClusterSnapshot, graph *aiops.DependencyGraph) {
	m.IdleAfterSeconds = idleAfterSeconds
	if graph == nil {
		return
	}
	idle := map[[2]string]bool{}
	endpoints := map[string]bool{}
	for _, e := range graph.Edges {
		if e.Type != "calls" {
			continue
		}
		endpoints[e.From], endpoints[e.To] = true, true
		if !e.InUse() {
			idle[[2]string{e.From, e.To}] = true
		}
	}
	if len(idle) == 0 {
		return
	}
	keyOf := map[string]string{}
	for _, n := range m.Nodes {
		if n.Kind != "service" {
			continue
		}
		env := n.Environment
		key := serviceEntityKey(snap, n.Namespace, n.Name, &env)
		if !endpoints[key] && env == "" {
			key = serviceEntityKey(snap, n.Namespace, n.Name, nil)
		}
		keyOf[n.ID] = key
	}
	for i := range m.Edges {
		src, dst := keyOf[m.Edges[i].Source], keyOf[m.Edges[i].Target]
		if src != "" && dst != "" && idle[[2]string{src, dst}] {
			m.Edges[i].Idle = true
		}
	}
}
