package query

import (
	"context"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/common/logger"
)

var servicesLog = logger.Module("Services")

// activeIncidentRoots 进行中事件的源头服务（namespace/name → 事件编号）：领头实体是 Service 的直接取；
// 是 Pod 或工作负载的，取主体（工作负载）同名的服务（与服务详情按同名找工作负载同一个约定）
func activeIncidentRoots(ctx context.Context, engine aiops.Engine, clusterID string) map[string]string {
	out := map[string]string{}
	if engine == nil {
		return out
	}
	list, _, err := engine.GetIncidents(ctx, aiops.IncidentQueryOpts{ClusterID: clusterID, Phase: aiops.PhaseActive, Grouped: true, Limit: 50})
	if err != nil {
		servicesLog.Warn("读进行中的事件失败，不标源头", "cluster", clusterID, "err", err)
		return out
	}
	for _, inc := range list {
		ns, kind, name := aiops.SplitEntityKey(inc.RootCause)
		if kind != "service" {
			ns, _, name = aiops.SplitEntityKey(inc.Subject)
		}
		if name == "" {
			continue
		}
		if _, ok := out[ns+"/"+name]; !ok {
			out[ns+"/"+name] = inc.ID
		}
	}
	return out
}

// markIncidentPath 在依赖图上标出源头，以及从入口一路调到源头的那几条线（顺着「谁调用它」往上找）
func markIncidentPath(m *model.ServiceMapView, roots map[string]string) {
	if len(roots) == 0 {
		return
	}
	callers := map[string][]int{} // 目标 → 指向它的边
	for i, e := range m.Edges {
		callers[e.Target] = append(callers[e.Target], i)
	}
	onPath := map[string]bool{}
	for i := range m.Nodes {
		if id, ok := roots[m.Nodes[i].ID]; ok {
			m.Nodes[i].IncidentID = id
			onPath[m.Nodes[i].ID] = true
		}
	}
	queue := make([]string, 0, len(onPath))
	for id := range onPath {
		queue = append(queue, id)
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, i := range callers[cur] {
			m.Edges[i].OnIncidentPath = true
			if src := m.Edges[i].Source; !onPath[src] {
				onPath[src] = true
				queue = append(queue, src)
			}
		}
	}
}
