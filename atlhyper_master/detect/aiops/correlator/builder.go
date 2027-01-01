// atlhyper_master_v2/aiops/correlator/builder.go
// 从 ClusterSnapshot 构建依赖图 DAG
package correlator

import (
	"time"

	"AtlHyper/atlhyper_master/services/callgraph"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	logmodel "AtlHyper/model_v3/log"
	"AtlHyper/model_v3/slo"
)

// BuildFromSnapshot 从快照构建完整依赖图
// otel 参数独立传入（而非从 snap.OTel 读取），便于 AIOps 引擎控制数据源。
// names：K8s Service 名与链路里的服务名不同时，K8s Service 的边（选中的 Pod、Ingress 对象与入口转给它）挂到链路名的实体上，
// 一个服务只有一个实体；nil 时每个 K8s Service 按自己的名字成实体
func BuildFromSnapshot(clusterID string, snap *cluster.ClusterSnapshot, otel *cluster.OTelSnapshot, names aiops.ServiceEntityNames) *aiops.DependencyGraph {
	g, _ := BuildWithTargets(clusterID, snap, otel, names, nil)
	return g
}

// BuildWithTargets 同 BuildFromSnapshot，另给出这一轮的「服务键 → 评分目标」（ServiceTargets）：链路里的服务自己不在图上、
// 按对应规则唯一归到图上某个 K8s Service 的服务实体时，它的调用边已经换到那个实体上，确定性信号由调用方按同一张表换过去。
// keepOwn 为真的服务键这一轮不换（它自己的键上还有没结束的事件）；nil = 都可以换
func BuildWithTargets(clusterID string, snap *cluster.ClusterSnapshot, otel *cluster.OTelSnapshot, names aiops.ServiceEntityNames, keepOwn func(serviceKey string) bool) (*aiops.DependencyGraph, ServiceTargets) {
	g := aiops.NewDependencyGraph(clusterID)
	// 服务实体键带环境（aiops.ServiceID）：只知道命名空间与服务名的来源（K8s Service、入口、日志）按这一轮服务清单认环境
	keys := serviceKeyIndex(otel)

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
		id := names.IdentityOf(svc.Summary.Namespace, svc.Summary.Name)
		svcKey := keys.K8sServiceKey(names, svc.Summary.Namespace, svc.Summary.Name)
		g.AddNode(svcKey, "service", id.Namespace, id.Name, nil)

		if len(svc.Selector) == 0 {
			continue
		}
		for j := range snap.Pods {
			pod := &snap.Pods[j]
			if svc.Summary.Namespace != pod.Summary.Namespace {
				continue
			}
			if serviceresolve.SelectorMatches(svc.Selector, pod.Labels) {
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
					svcKey := keys.K8sServiceKey(names, ing.Summary.Namespace, path.Backend.Service.Name)
					g.AddEdge(ingKey, svcKey, "routes_to", 1.0)
				}
			}
		}
	}

	// 4. 入口（SLO）→ Service (routes_to)：入口指标按服务标识（K8s Service 名）上报，落到该服务的入口实体上，
	// 与服务连起来，入口的异常才能沿依赖图传到后端。入口实体的键仍按 K8s 名（它的基线在这个键上）
	for _, serviceKey := range entryServices(snap, otel, func(ns, name string) bool { return g.Nodes[keys.K8sServiceKey(names, ns, name)] != nil }) {
		ns, svcName := slo.SplitServiceKey(serviceKey)
		ingKey := aiops.IngressEntityKey(serviceKey)
		id := names.IdentityOf(ns, svcName)
		svcKey := keys.K8sServiceKey(names, ns, svcName)
		g.AddNode(ingKey, "ingress", ns, svcName, nil)
		g.AddNode(svcKey, "service", id.Namespace, id.Name, nil)
		g.AddEdge(ingKey, svcKey, "routes_to", 1.0)
	}

	// 5. 有链路数据的服务（服务清单）与日志里有错误的服务都是服务实体：没有调用边、集群里也没有对应 K8s Service 的服务照样在图上，
	// 它的异常（与服务指标同一拼法：命名空间 + 服务名）才评得到分。先认链路里的（自己不在图上的按 serviceRouter.targetOf 并到
	// K8s Service 的实体上，并不上的各成实体），再认只靠错误日志露面的
	router := newServiceRouter(g, snap, names, keys, keepOwn)
	if otel != nil {
		router.addTracedServices(tracedServiceRefs(otel.APMServices))
		if otel.LogsSummary != nil {
			addServiceEntities(g, snap, loggedServiceRefs(otel.LogsSummary.ServiceErrors, keys))
		}
	}

	// 6. Service → Service (calls，来自合成的调用边 callgraph，去重；规则见 ServiceCalls)：两端按第 5 步同一个对应换到目标上。
	// 拓扑是沿用上一份的（Agent 标了查询失败）：这些边按那一份查到的时刻记，依赖图管理器不拿它续期
	if otel != nil {
		router.addCalls(ServiceCalls(snap, otel.APMTopology, keys))
		if seenAt, reused := topologySeenAt(otel); reused {
			for _, edge := range g.Edges {
				if edge.Type == "calls" {
					at := seenAt
					edge.LastSeen = &at
				}
			}
		}
	}

	// 7. 虚拟实体：logs/global（OTel 日志聚合节点）
	if otel != nil && otel.LogsSummary != nil {
		logsKey := aiops.EntityKey(aiops.ClusterScope, "logs", "global")
		g.AddNode(logsKey, "logs", aiops.ClusterScope, "Log Summary", nil)
	}

	// 8. 定时任务与 Job：没有依赖边，只是确定性信号「Job 失败」的落点；定时任务一直在图里，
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
	return g, router.routed
}

// serviceRef 一个服务（命名空间 + 服务名 + 环境，命名空间与 APM 服务同一取法）
type serviceRef struct{ Namespace, Name, Env string }

// serviceKeyIndex 这一轮的（命名空间，服务名）→ 环境（aiops.ServiceKeyIndexOf）；没带 OTel 时为空索引（键都不带环境）
func serviceKeyIndex(otel *cluster.OTelSnapshot) *aiops.ServiceKeyIndex {
	return aiops.ServiceKeyIndexOf(otel)
}

func tracedServiceRefs(services []apm.APMService) []serviceRef {
	out := make([]serviceRef, 0, len(services))
	for i := range services {
		out = append(out, serviceRef{services[i].Namespace, services[i].Name, services[i].Environment})
	}
	return out
}

// loggedServiceRefs 日志概要里按服务的 ERROR 条数列到的服务（旧版 Agent 不带时为空）；日志还不分环境，按这一轮服务清单认环境
func loggedServiceRefs(counts []logmodel.ServiceErrorCount, keys *aiops.ServiceKeyIndex) []serviceRef {
	out := make([]serviceRef, 0, len(counts))
	for _, c := range counts {
		id := keys.ResolveReported(c.Namespace, c.Service, c.Environment)
		out = append(out, serviceRef{id.Namespace, id.Name, id.Env})
	}
	return out
}

// addServiceEntities 把只靠错误日志露面、还不在图上的服务加成服务实体（链路里的服务走 serviceRouter.addTracedServices）。
// 按服务名对应规则（serviceresolve.Resolver.ResolveService）与某个 K8s Service 认到同一个工作负载的，那个 K8s Service 已有实体
// （第 2 步，按链路名合并过），不另成节点：日志里的另一个名字（如改名前后）不另开一起事件
func addServiceEntities(g *aiops.DependencyGraph, snap *cluster.ClusterSnapshot, services []serviceRef) {
	var k8sWorkloads map[string]bool // 「命名空间|工作负载的完整身份」→ 有 K8s Service 认到它；用到时才算
	for _, svc := range services {
		if svc.Name == "" {
			continue
		}
		key := aiops.ServiceKey(svc.Namespace, svc.Name, svc.Env)
		if g.Nodes[key] != nil {
			continue
		}
		if k8sWorkloads == nil {
			k8sWorkloads = k8sServiceWorkloads(snap)
		}
		if w := serviceresolve.Of(snap).ResolveService(svc.Namespace, svc.Name).ObjectKey(); w != "" && k8sWorkloads[svc.Namespace+"|"+w] {
			continue
		}
		g.AddNode(key, "service", entityNamespace(svc.Namespace), svc.Name, nil)
	}
}

// k8sServiceWorkloads 各 K8s Service 按对应规则认到的工作负载（「命名空间|落点的 K8s 命名空间/类型/名字」，cluster.ObjectKey）；
// 认不出的不列。⛔ 不只比类型/名字：落在不同 K8s 命名空间的同名工作负载不是同一个
func k8sServiceWorkloads(snap *cluster.ClusterSnapshot) map[string]bool {
	out := map[string]bool{}
	for i := range snap.Services {
		svc := &snap.Services[i].Summary
		if w := serviceresolve.Of(snap).ResolveService(svc.Namespace, svc.Name).ObjectKey(); w != "" {
			out[svc.Namespace+"|"+w] = true
		}
	}
	return out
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

// ServiceCall 依赖图上的一条 calls 边（两端的实体键）与合成它的那条调用边（callgraph）
type ServiceCall struct {
	From, To                string
	FromNamespace, FromName string
	ToNamespace, ToName     string
	Edge                    callgraph.Edge
}

// ServiceCalls 依赖图里服务之间的 calls 边（第 6 步；事件的被连带对象按同一份边取调用一侧的证据）。
// 调用方记的出站段为准：被调方这段时间没有自己的段（没起来）时边照样在。调用方须是拓扑里的服务节点（有服务端的段），
// 只有被调方记录的边两端都须是拓扑里的服务节点；两端按（命名空间，服务名，环境）拼实体键（对端认不准环境时按 keys 认），
// 数据库不是服务实体，跳过；同一对实体只留第一条。topo 为 nil 时为空
func ServiceCalls(snap *cluster.ClusterSnapshot, topo *apm.Topology, keys *aiops.ServiceKeyIndex) []ServiceCall {
	if topo == nil {
		return nil
	}
	nodesByID := make(map[string]apm.TopologyNode, len(topo.Nodes))
	for _, n := range topo.Nodes {
		nodesByID[n.Id] = n
	}
	var out []ServiceCall
	seen := make(map[[2]string]bool)
	for _, edge := range callgraph.Build(snap, topo).Edges {
		if edge.Kind != callgraph.KindService {
			continue
		}
		src, srcOK := apmServiceNode(nodesByID, edge.Source)
		if !srcOK {
			continue
		}
		dstNs, dstName, dstEnv := edge.TargetNamespace, edge.TargetName, edge.TargetEnv
		if edge.Basis == model.CallBasisCallee {
			dst, dstOK := apmServiceNode(nodesByID, edge.Target)
			if !dstOK {
				continue
			}
			dstNs, dstName, dstEnv = dst.Namespace, dst.Name, dst.Environment
		}
		srcKey := aiops.ServiceKey(src.Namespace, src.Name, src.Environment)
		dstID := aiops.ServiceID{Namespace: dstNs, Name: dstName, Env: dstEnv}
		if dstEnv == "" {
			dstID = keys.Resolve(dstNs, dstName)
		}
		dstKey := dstID.Key()
		if seen[[2]string{srcKey, dstKey}] {
			continue
		}
		seen[[2]string{srcKey, dstKey}] = true
		out = append(out, ServiceCall{From: srcKey, To: dstKey, FromNamespace: src.Namespace, FromName: src.Name,
			ToNamespace: dstNs, ToName: dstName, Edge: edge})
	}
	return out
}

// topologySeenAt 这一轮的服务拓扑是沿用上一份的（StaleSignals 里有 apm_topology）时，那一份查到的时刻（不知道为零值：按很久以前算）；
// 这一轮查到的返回 false
func topologySeenAt(otel *cluster.OTelSnapshot) (time.Time, bool) {
	for _, k := range otel.StaleSignals {
		if k.Kind == cluster.OTelSignalTopology {
			return k.LastSuccessAt, true
		}
	}
	return time.Time{}, false
}
