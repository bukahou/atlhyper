// atlhyper_master_v2/aiops/correlator/builder.go
// 从 ClusterSnapshot 构建依赖图 DAG
package correlator

import (
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/callgraph"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/slo"
)

// BuildFromSnapshot 从快照构建完整依赖图
// otel 参数独立传入（而非从 snap.OTel 读取），便于 AIOps 引擎控制数据源。
// names：K8s Service 名与链路里的服务名不同时，K8s Service 的边（选中的 Pod、Ingress 对象与入口转给它）挂到链路名的实体上，
// 一个服务只有一个实体；nil 时每个 K8s Service 按自己的名字成实体
func BuildFromSnapshot(clusterID string, snap *cluster.ClusterSnapshot, otel *cluster.OTelSnapshot, names aiops.ServiceEntityNames) *aiops.DependencyGraph {
	g := aiops.NewDependencyGraph(clusterID)

	// 1. Pod → Node (runs_on)
	for i := range snap.Pods {
		pod := &snap.Pods[i]
		podKey := aiops.EntityKey(pod.Summary.Namespace, "pod", pod.Summary.Name)
		g.AddNode(podKey, "pod", pod.Summary.Namespace, pod.Summary.Name, nil)

		if pod.Summary.NodeName != "" {
			nodeKey := aiops.EntityKey(aiops.ClusterScope, "node", pod.Summary.NodeName)
			g.AddNode(nodeKey, "node", aiops.ClusterScope, pod.Summary.NodeName, nil)
			g.AddEdge(podKey, nodeKey, "runs_on", 1.0)
		}
	}

	// 2. Service → Pod (selects)：几个 K8s Service 并到同一个实体、选中同一个 Pod 时只连一条
	selects := make(map[string]bool)
	for i := range snap.Services {
		svc := &snap.Services[i]
		name := names.NameOf(svc.Summary.Namespace, svc.Summary.Name)
		svcKey := aiops.EntityKey(svc.Summary.Namespace, "service", name)
		g.AddNode(svcKey, "service", svc.Summary.Namespace, name, nil)

		if len(svc.Selector) == 0 {
			continue
		}
		for j := range snap.Pods {
			pod := &snap.Pods[j]
			if svc.Summary.Namespace != pod.Summary.Namespace {
				continue
			}
			if matchSelector(svc.Selector, pod.Labels) {
				podKey := aiops.EntityKey(pod.Summary.Namespace, "pod", pod.Summary.Name)
				if selects[svcKey+"->"+podKey] {
					continue
				}
				selects[svcKey+"->"+podKey] = true
				g.AddEdge(svcKey, podKey, "selects", 1.0)
			}
		}
	}

	// 3. Ingress → Service (routes_to)
	for i := range snap.Ingresses {
		ing := &snap.Ingresses[i]
		ingKey := aiops.EntityKey(ing.Summary.Namespace, "ingress", ing.Summary.Name)
		g.AddNode(ingKey, "ingress", ing.Summary.Namespace, ing.Summary.Name, nil)

		for _, rule := range ing.Spec.Rules {
			for _, path := range rule.Paths {
				if path.Backend != nil && path.Backend.Service != nil {
					svcKey := aiops.EntityKey(ing.Summary.Namespace, "service", names.NameOf(ing.Summary.Namespace, path.Backend.Service.Name))
					g.AddEdge(ingKey, svcKey, "routes_to", 1.0)
				}
			}
		}
	}

	// 4. 入口（SLO）→ Service (routes_to)：入口指标按服务标识（K8s Service 名）上报，落到该服务的入口实体上，
	// 与服务连起来，入口的异常才能沿依赖图传到后端。入口实体的键仍按 K8s 名（它的基线在这个键上）
	if otel != nil {
		for i := range otel.SLOIngress {
			serviceKey := otel.SLOIngress[i].ServiceKey
			if serviceKey == "" {
				continue
			}
			ns, svcName := slo.SplitServiceKey(serviceKey)
			ingKey := aiops.IngressEntityKey(serviceKey)
			entityName := names.NameOf(ns, svcName)
			svcKey := aiops.EntityKey(ns, "service", entityName)
			g.AddNode(ingKey, "ingress", ns, svcName, nil)
			g.AddNode(svcKey, "service", ns, entityName, nil)
			g.AddEdge(ingKey, svcKey, "routes_to", 1.0)
		}
	}

	// 5. Service → Service (calls，来自合成的调用边 callgraph，去重)
	// 调用方记的出站段为准：被调方这段时间没有自己的段（没起来）时边照样在。调用方须是拓扑里的服务节点（有服务端的段），
	// 只有被调方记录的边两端都须是拓扑里的服务节点（与原来一致）；两端按命名空间 + 服务名拼实体键，数据库不是服务实体，跳过
	if otel != nil && otel.APMTopology != nil {
		nodesByID := make(map[string]apm.TopologyNode, len(otel.APMTopology.Nodes))
		for _, n := range otel.APMTopology.Nodes {
			nodesByID[n.Id] = n
		}
		edgeSet := make(map[string]bool) // "srcKey->dstKey" 去重
		for _, edge := range callgraph.Build(snap, otel.APMTopology).Edges {
			if edge.Kind != callgraph.KindService {
				continue
			}
			src, srcOK := apmServiceNode(nodesByID, edge.Source)
			if !srcOK {
				continue
			}
			dstNs, dstName := edge.TargetNamespace, edge.TargetName
			if edge.Basis == model.CallBasisCallee {
				dst, dstOK := apmServiceNode(nodesByID, edge.Target)
				if !dstOK {
					continue
				}
				dstNs, dstName = dst.Namespace, dst.Name
			}
			srcKey := aiops.EntityKey(src.Namespace, "service", src.Name)
			dstKey := aiops.EntityKey(dstNs, "service", dstName)
			dedupKey := srcKey + "->" + dstKey
			if edgeSet[dedupKey] {
				continue
			}
			edgeSet[dedupKey] = true
			g.AddNode(srcKey, "service", entityNamespace(src.Namespace), src.Name, nil)
			g.AddNode(dstKey, "service", entityNamespace(dstNs), dstName, nil)
			g.AddEdge(srcKey, dstKey, "calls", 1.0)
		}
	}

	// 6. 虚拟实体：logs/global（OTel 日志聚合节点）
	if otel != nil && otel.LogsSummary != nil {
		logsKey := aiops.EntityKey(aiops.ClusterScope, "logs", "global")
		g.AddNode(logsKey, "logs", aiops.ClusterScope, "Log Summary", nil)
	}

	// 7. 定时任务与 Job：没有依赖边，只是确定性信号「Job 失败」的落点；定时任务一直在图里，
	// 它名下一个 Pod 都没有时（OnFailure 超限后 Pod 被删）主体仍然在，不会被当成「对象已删除」
	for i := range snap.CronJobs {
		cj := &snap.CronJobs[i]
		g.AddNode(aiops.EntityKey(cj.Namespace, "cronjob", cj.Name), "cronjob", cj.Namespace, cj.Name, nil)
	}
	for i := range snap.Jobs {
		job := &snap.Jobs[i]
		g.AddNode(aiops.EntityKey(job.Namespace, "job", job.Name), "job", job.Namespace, job.Name, nil)
	}

	g.RebuildIndex()
	return g
}

// matchSelector 检查 Pod Labels 是否匹配 Service Selector
func matchSelector(selector, labels map[string]string) bool {
	if len(selector) == 0 {
		return false
	}
	for k, v := range selector {
		if labels[k] != v {
			return false
		}
	}
	return true
}

// apmServiceNode 按 Id 取 APM 拓扑里的服务节点。不认识的 Id、非服务节点（如数据库）返回 false；
// 旧版 Agent 不填 Type，按服务处理
func apmServiceNode(nodesByID map[string]apm.TopologyNode, id string) (apm.TopologyNode, bool) {
	node, ok := nodesByID[id]
	if !ok || (node.Type != "" && node.Type != "service") {
		return apm.TopologyNode{}, false
	}
	return node, true
}

// entityNamespace 实体所在的命名空间：空值按集群级（与 aiops.EntityKey 一致）
func entityNamespace(namespace string) string {
	if namespace == "" {
		return aiops.ClusterScope
	}
	return namespace
}
