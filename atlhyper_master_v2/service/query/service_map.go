// atlhyper_master_v2/service/query/service_map.go
// 依赖图：拓扑的服务与数据库 + Ingress 的域名作为入口，分成 入口 / 网关与前端 / 业务 / 数据 四层，业务层再按调用深度分列
package query

import (
	"context"
	"sort"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/callgraph"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/service/query/sloview"
	"AtlHyper/atlhyper_master_v2/serviceresolve"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/slo"
)

// entryWindowSeconds 入口的状态按最近多长一段判：快照里的入口数据是 Agent 按这么久查的
const entryWindowSeconds = int(slo.IngressRecentWindow / time.Second)

// GetServiceMap 依赖图；集群还没有快照时返回 (nil, nil)，有快照但没有拓扑数据时节点与线都是空的
func (q *ServicesQuery) GetServiceMap(ctx context.Context, clusterID string, win *model.APMWindow) (*model.ServiceMapView, error) {
	snap, err := q.store.GetSnapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	window := apmDataWindow(snap, win)
	snap = withAPMWindow(snap, win)
	if snap.OTel == nil || snap.OTel.APMTopology == nil {
		return &model.ServiceMapView{Nodes: []model.ServiceMapNode{}, Edges: []model.ServiceMapEdge{}, Hosts: []model.ServiceMapHost{},
			IdleAfterSeconds: idleAfterSeconds, EntryWindowSeconds: entryWindowSeconds, Window: window}, nil
	}
	risks := map[string]*aiops.EntityRisk{}
	if q.aiopsEngine != nil {
		for _, r := range q.aiopsEngine.GetEntityRisks(clusterID, "", 0) {
			risks[r.EntityKey] = r
		}
	}
	m := serviceMap(snap, risks, q.entryJudge(ctx, clusterID, snap))
	markIncidentPath(m, activeIncidentRoots(ctx, q.aiopsEngine, clusterID).byNode(snap, m))
	var graph *aiops.DependencyGraph
	if q.aiopsEngine != nil {
		graph = q.aiopsEngine.GetGraph(clusterID)
	}
	markIdleCalls(m, snap, graph)
	m.Window = window
	return m, nil
}

// entryJudge 入口节点按 SLO 目标判状态用（快照里最近 slo.IngressRecentWindow 的入口数据 + 集群的 SLO 目标）；目标没读到时为 nil（入口一律未知）
func (q *ServicesQuery) entryJudge(ctx context.Context, clusterID string, snap *cluster.ClusterSnapshot) *sloview.EntryJudge {
	if q.sloTargets == nil || snap.OTel == nil {
		return nil
	}
	targets, err := q.sloTargets.GetSLOTargets(ctx, clusterID)
	if err != nil {
		servicesLog.Warn("读 SLO 目标失败，依赖图入口的状态写未知", "cluster", clusterID, "err", err)
		return nil
	}
	return sloview.NewEntryJudge(snap.OTel.SLOIngress, targets)
}

// serviceMap judge 为 nil 时入口的状态都是未知
func serviceMap(snap *cluster.ClusterSnapshot, risks map[string]*aiops.EntityRisk, judge *sloview.EntryJudge) *model.ServiceMapView {
	topo := snap.OTel.APMTopology
	out := &model.ServiceMapView{Nodes: []model.ServiceMapNode{}, Edges: []model.ServiceMapEdge{}, Hosts: []model.ServiceMapHost{}, EntryWindowSeconds: entryWindowSeconds}
	apmByID := map[string]int{}
	for i := range snap.OTel.APMServices {
		a := &snap.OTel.APMServices[i]
		apmByID[apm.ServiceNodeID(a.Namespace, a.Name, a.Environment)] = i
	}

	// 入口：对外域名 → 后端服务（HTTPRoute 与 Ingress 合并后的那份；只连到拓扑里有的服务）。
	// 路由的后端是 K8s Service 名，拓扑节点是链路名：名字对不上时按服务名对应规则连到同一个服务
	inTopo := map[string]bool{}
	topoByWorkload := map[string][]string{} // 落点的 K8s 命名空间/类型/名字（cluster.ObjectKey）→ 拓扑里的服务节点
	topoByName := map[string][]string{}     // 命名空间/服务名 → 拓扑里的服务节点（几个环境是几个节点）
	for _, n := range topo.Nodes {
		inTopo[n.Id] = true
		if n.Type == "" || n.Type == "service" {
			topoByName[n.Namespace+"/"+n.Name] = append(topoByName[n.Namespace+"/"+n.Name], n.Id)
			if k := serviceresolve.Of(snap).ResolveService(n.Namespace, n.Name).ObjectKey(); k != "" {
				topoByWorkload[k] = append(topoByWorkload[k], n.Id)
			}
		}
	}
	topoTargets := func(backend string) []string {
		if ids := topoByName[backend]; len(ids) > 0 {
			return ids
		}
		ns, name, ok := strings.Cut(backend, "/")
		if !ok {
			return nil
		}
		if k := serviceresolve.Of(snap).ResolveService(ns, name).ObjectKey(); k != "" {
			return topoByWorkload[k]
		}
		return nil
	}
	edgeTier := map[string]bool{}
	entries := map[string]bool{}
	entryBackends := map[string][]string{} // 入口 → 路由里它的全部后端（判状态用，不只拓扑里有的）
	linked := map[string]bool{}            // 入口 → 节点，去重（同一个服务的几个 K8s Service 都在路由里时）
	for _, route := range snap.EntryRoutes() {
		entryBackends[route.Host] = append(entryBackends[route.Host], route.Backends...)
		for _, backend := range route.Backends {
			for _, target := range topoTargets(backend) {
				if linked[route.Host+"→"+target] {
					continue
				}
				linked[route.Host+"→"+target] = true
				entryID := "entry:" + route.Host
				if !entries[entryID] {
					entries[entryID] = true
					out.Nodes = append(out.Nodes, model.ServiceMapNode{ID: entryID, Kind: "entry", Tier: model.MapTierEntry, Name: route.Host, NodeNames: []string{}})
				}
				edgeTier[target] = true
				out.Edges = append(out.Edges, model.ServiceMapEdge{Source: entryID, Target: target, Tone: model.ToneOK})
			}
		}
	}

	for i := range out.Nodes {
		if n := &out.Nodes[i]; n.Kind == "entry" {
			n.Status = entryStatus(judge.Status(n.Name, entryBackends[n.Name]))
		}
	}

	status := map[string]model.ViewStatus{}
	riskOf := newServiceRiskIndex(snap, risks)
	for _, n := range topo.Nodes {
		node := model.ServiceMapNode{ID: n.Id, Name: n.Name, Namespace: n.Namespace, RPS: n.RPS, ErrorPct: round2((1 - n.SuccessRate) * 100), P95Ms: n.P95Ms,
			NodeNames: []string{}}
		if n.Type == "database" {
			node.Kind, node.Tier, node.Namespace = "database", model.MapTierData, ""
			node.Status = healthStatus(n.Status)
			if system, short, ok := apm.RandomDatabase(n.Name); ok {
				node.RandomDatabase = &model.RandomDatabase{System: system, Short: short}
			}
		} else {
			node.Kind, node.Tier = "service", model.MapTierApp
			if edgeTier[n.Id] {
				node.Tier = model.MapTierEdge
			}
			node.Environment = n.Environment
			node.Status = ServiceStatus(riskOf.of(n.Namespace, n.Name, &n.Environment))
			if i, ok := apmByID[n.Id]; ok {
				node.P95Ms = snap.OTel.APMServices[i].P95Ms // 与服务列表同一个口径（15 分钟窗口）
			}
			node.NodeNames = serviceNodeNames(snap, n.Namespace, n.Name)
		}
		status[n.Id] = node.Status
		out.Nodes = append(out.Nodes, node)
	}
	// 线读合成的调用边（callgraph）：调用方记的为准；被调方这段时间没有自己的段（没起来）时补上它的方块，线照样连上
	calls := callgraph.Build(snap, topo).Edges
	depthEdges := make([]apm.TopologyEdge, 0, len(calls))
	for _, e := range calls {
		if !inTopo[e.Source] {
			continue
		}
		if !inTopo[e.Target] {
			if e.Kind != callgraph.KindService {
				continue
			}
			inTopo[e.Target] = true
			node := model.ServiceMapNode{ID: e.Target, Kind: "service", Tier: model.MapTierApp, Name: e.TargetName, Namespace: e.TargetNamespace,
				Environment: e.TargetEnv,
				Status:      ServiceStatus(riskOf.of(e.TargetNamespace, e.TargetName, envOrUnknown(e.TargetEnv))), NodeNames: serviceNodeNames(snap, e.TargetNamespace, e.TargetName)}
			status[e.Target] = node.Status
			out.Nodes = append(out.Nodes, node)
		}
		tone := model.ToneOK
		if st := status[e.Target]; st.Code == model.ServiceSlow || st.Tone == model.ToneCrit {
			tone = st.Tone
		}
		if ct := e.Tone(); ct == model.ToneCrit || ct == model.ToneWarn && tone == model.ToneOK {
			tone = ct
		}
		out.Edges = append(out.Edges, model.ServiceMapEdge{Source: e.Source, Target: e.Target, RPS: e.RPS, TimeSharePct: e.TimeSharePct, Tone: tone})
		depthEdges = append(depthEdges, apm.TopologyEdge{Source: e.Source, Target: e.Target})
	}
	out.Hosts = mapHosts(out.Nodes)
	setAppDepths(out.Nodes, depthEdges)
	distinguishServiceNodes(out.Nodes)
	tierOrder := map[string]int{model.MapTierEntry: 0, model.MapTierEdge: 1, model.MapTierApp: 2, model.MapTierData: 3}
	sort.SliceStable(out.Nodes, func(i, j int) bool {
		a, b := out.Nodes[i], out.Nodes[j]
		if tierOrder[a.Tier] != tierOrder[b.Tier] {
			return tierOrder[a.Tier] < tierOrder[b.Tier]
		}
		if a.Depth != b.Depth {
			return a.Depth < b.Depth
		}
		return a.Name < b.Name
	})
	return out
}

// setAppDepths 业务层的每个服务排在第几列（appDepths）；网关与前端直接调用的服务从入口一侧开始分
func setAppDepths(nodes []model.ServiceMapNode, edges []apm.TopologyEdge) {
	app, edgeTier := map[string]bool{}, map[string]bool{}
	for _, n := range nodes {
		switch n.Tier {
		case model.MapTierApp:
			app[n.ID] = true
		case model.MapTierEdge:
			edgeTier[n.ID] = true
		}
	}
	fromEdge := map[string]bool{}
	for _, e := range edges {
		if edgeTier[e.Source] && app[e.Target] {
			fromEdge[e.Target] = true
		}
	}
	depth := appDepths(app, edges, fromEdge)
	for i := range nodes {
		nodes[i].Depth = depth[nodes[i].ID]
	}
}

// serviceNodeNames 服务的 Pod 落在哪些节点（按 serviceresolve.Resolver.ServicePods 认，排序、去重）；对不上时为空数组
func serviceNodeNames(snap *cluster.ClusterSnapshot, namespace, name string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, p := range serviceresolve.Of(snap).ServicePods(namespace, name) {
		if n := p.Summary.NodeName; n != "" && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// mapHosts 按节点归组：每个节点上的服务方块（按名字），有异常（warn / crit）的服务多的节点在前，再按节点名
func mapHosts(nodes []model.ServiceMapNode) []model.ServiceMapHost {
	byNode := map[string]*model.ServiceMapHost{}
	for _, n := range nodes {
		troubled := n.Status.Tone == model.ToneWarn || n.Status.Tone == model.ToneCrit
		for _, host := range n.NodeNames {
			h := byNode[host]
			if h == nil {
				h = &model.ServiceMapHost{Node: host, ServiceIDs: []string{}}
				byNode[host] = h
			}
			h.ServiceIDs = append(h.ServiceIDs, n.ID)
			if troubled {
				h.Troubled++
			}
		}
	}
	out := make([]model.ServiceMapHost, 0, len(byNode))
	for _, h := range byNode {
		sort.Strings(h.ServiceIDs)
		out = append(out, *h)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Troubled != out[j].Troubled {
			return out[i].Troubled > out[j].Troubled
		}
		return out[i].Node < out[j].Node
	})
	return out
}

// entryStatus 入口按 SLO 目标判出的状态（sloview.EntryJudge）→ 界面状态
func entryStatus(sloStatus string) model.ViewStatus {
	switch model_v3.HealthStatus(sloStatus) {
	case model_v3.HealthStatusCritical:
		return model.ViewStatus{Tone: model.ToneCrit, Code: model.EntryErrorsOverTarget}
	case model_v3.HealthStatusWarning:
		return model.ViewStatus{Tone: model.ToneWarn, Code: model.EntrySlowOverTarget}
	case model_v3.HealthStatusHealthy:
		return model.ViewStatus{Tone: model.ToneOK, Code: model.ServiceOK}
	}
	return model.ViewStatus{Tone: model.ToneUnknown, Code: model.ServiceUnknown}
}

// healthStatus 拓扑里数据库节点的健康（Agent 按成功率给）→ 界面状态
func healthStatus(h model_v3.HealthStatus) model.ViewStatus {
	switch h {
	case model_v3.HealthStatusCritical:
		return model.ViewStatus{Tone: model.ToneCrit, Code: model.ServiceSlow}
	case model_v3.HealthStatusWarning:
		return model.ViewStatus{Tone: model.ToneWarn, Code: model.ServiceSlow}
	case model_v3.HealthStatusHealthy:
		return model.ViewStatus{Tone: model.ToneOK, Code: model.ServiceOK}
	}
	return model.ViewStatus{Tone: model.ToneUnknown, Code: model.ServiceUnknown}
}

// envOrUnknown 调用边一端的环境：空串是「认不准」（对端解析没认出环境），按 nil（这一轮只有一个环境时就是它）
func envOrUnknown(env string) *string {
	if env == "" {
		return nil
	}
	return &env
}

// distinguishServiceNodes 同名的服务方块标上靠什么分开（入口、数据库不参与）
func distinguishServiceNodes(nodes []model.ServiceMapNode) {
	ids := make([]model.ServiceIdentity, len(nodes))
	for i, n := range nodes {
		if n.Kind == "service" {
			ids[i] = model.ServiceIdentity{Name: n.Name, Namespace: n.Namespace, Environment: n.Environment}
		}
	}
	for i, by := range model.DistinguishSameNames(ids) {
		nodes[i].DistinguishBy = by
	}
}
