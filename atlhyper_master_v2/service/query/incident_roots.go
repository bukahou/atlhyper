package query

import (
	"context"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/subject"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/serviceresolve"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/cluster"
)

var servicesLog = logger.Module("Services")

// incidentRoot 一起进行中事件的源头：领头实体是服务的记服务名；否则记主体（是工作负载时记工作负载）
type incidentRoot struct {
	id, namespace string
	service       string // 领头实体是服务时它的名字（K8s Service 名或链路名）；主体不是工作负载时为主体的名字
	objectKey     string // 主体是工作负载时「K8s 命名空间/类型/名字」（与 serviceresolve.ServiceTarget.ObjectKey 同一格式）
	// env 领头实体是带环境的服务实体时它的环境：只标这个环境的那一行；空串 = 不分环境（环境进键之前的事件、或不是服务）
	env string
}

// incidentRoots 进行中事件的源头，按事件列表的顺序
type incidentRoots []incidentRoot

// activeIncidentRoots 进行中事件的源头；读失败时为空（不标源头）
func activeIncidentRoots(ctx context.Context, engine aiops.Engine, clusterID string) incidentRoots {
	if engine == nil {
		return nil
	}
	list, _, err := engine.GetIncidents(ctx, aiops.IncidentQueryOpts{ClusterID: clusterID, Phase: aiops.PhaseActive, Grouped: true, Expected: aiops.ExpectedExclude, Limit: 50})
	if err != nil {
		servicesLog.Warn("读进行中的事件失败，不标源头", "cluster", clusterID, "err", err)
		return nil
	}
	return rootsOf(list)
}

func rootsOf(list []*aiops.Incident) incidentRoots {
	var out incidentRoots
	for _, inc := range list {
		ns, kind, name := aiops.SplitEntityKey(inc.RootCause)
		r := incidentRoot{id: inc.ID, namespace: ns, service: name}
		if sid, ok := aiops.ParseServiceKey(inc.RootCause); ok {
			r.env = sid.Env
		}
		if kind != "service" {
			sns, _, sname := aiops.SplitEntityKey(inc.Subject)
			r = incidentRoot{id: inc.ID, namespace: sns, objectKey: subject.ObjectKey(inc.Subject)}
			if r.objectKey == "" {
				r.service = sname
			}
		}
		if r.service != "" || r.objectKey != "" {
			out = append(out, r)
		}
	}
	return out
}

// idOf 源头落在这个服务上的第一起事件：名字相同，或按对应规则（serviceresolve.Resolver.ResolveService）认到同一个工作负载（落点的 K8s 命名空间、类型、名字都相同）；没有为空串。
// env 是这一行的环境（nil = 不分环境）：源头带环境时只标同一个环境的那一行
func (rs incidentRoots) idOf(snap *cluster.ClusterSnapshot, namespace, name string, env *string) string {
	key, resolved := "", false
	for _, r := range rs {
		if r.namespace != namespace || (r.env != "" && env != nil && *env != r.env) {
			continue
		}
		if r.service == name {
			return r.id
		}
		if !resolved {
			key, resolved = serviceresolve.Of(snap).ResolveService(namespace, name).ObjectKey(), true
		}
		if key == "" {
			continue
		}
		rootKey := r.objectKey
		if rootKey == "" {
			rootKey = serviceresolve.Of(snap).ResolveService(namespace, r.service).ObjectKey()
		}
		if rootKey == key {
			return r.id
		}
	}
	return ""
}

// byNode 依赖图上各服务节点的源头事件（节点 ID → 事件编号）
func (rs incidentRoots) byNode(snap *cluster.ClusterSnapshot, m *model.ServiceMapView) map[string]string {
	out := map[string]string{}
	if len(rs) == 0 {
		return out
	}
	for _, n := range m.Nodes {
		if n.Kind != "service" {
			continue
		}
		if id := rs.idOf(snap, n.Namespace, n.Name, &n.Environment); id != "" {
			out[n.ID] = id
		}
	}
	return out
}

// markIncidentPath 在依赖图上标出源头（方块的状态同服务清单，见 statusWithIncident），以及从入口一路调到源头的那几条线（顺着「谁调用它」往上找）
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
			m.Nodes[i].Status = statusWithIncident(m.Nodes[i].Status, id)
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

// rowEnv 服务清单一行的环境：有链路数据的行按它的环境；没有链路数据的（K8s Service）不知道哪个环境，为 nil
func rowEnv(row model.ServiceRow) *string {
	if !row.Traced {
		return nil
	}
	return &row.Environment
}
