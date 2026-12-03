// atlhyper_master_v2/service/query/service_map.go
// 依赖图：拓扑的服务与数据库 + Ingress 的域名作为入口，分成 入口 / 网关与前端 / 业务 / 数据 四层
package query

import (
	"context"
	"sort"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
)

// GetServiceMap 依赖图；集群还没有快照时返回 (nil, nil)，有快照但没有拓扑数据时节点与线都是空的
func (q *ServicesQuery) GetServiceMap(ctx context.Context, clusterID string, win *model.APMWindow) (*model.ServiceMapView, error) {
	snap, err := q.store.GetSnapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	snap = withAPMWindow(snap, win)
	if snap.OTel == nil || snap.OTel.APMTopology == nil {
		return &model.ServiceMapView{Nodes: []model.ServiceMapNode{}, Edges: []model.ServiceMapEdge{}, Hosts: []model.ServiceMapHost{}}, nil
	}
	risks := map[string]*aiops.EntityRisk{}
	if q.aiopsEngine != nil {
		for _, r := range q.aiopsEngine.GetEntityRisks(clusterID, "", 0) {
			risks[r.EntityKey] = r
		}
	}
	m := serviceMap(snap, risks)
	markIncidentPath(m, activeIncidentRoots(ctx, q.aiopsEngine, clusterID))
	return m, nil
}

func serviceMap(snap *cluster.ClusterSnapshot, risks map[string]*aiops.EntityRisk) *model.ServiceMapView {
	topo := snap.OTel.APMTopology
	out := &model.ServiceMapView{Nodes: []model.ServiceMapNode{}, Edges: []model.ServiceMapEdge{}, Hosts: []model.ServiceMapHost{}}
	apmByID := map[string]int{}
	for i := range snap.OTel.APMServices {
		a := &snap.OTel.APMServices[i]
		apmByID[a.Namespace+"/"+a.Name] = i
	}

	// 入口：对外域名 → 后端服务（HTTPRoute 与 Ingress 合并后的那份；只连到拓扑里有的服务）
	inTopo := map[string]bool{}
	for _, n := range topo.Nodes {
		inTopo[n.Id] = true
	}
	edgeTier := map[string]bool{}
	entries := map[string]bool{}
	for _, route := range snap.EntryRoutes() {
		for _, target := range route.Backends {
			if !inTopo[target] {
				continue
			}
			entryID := "entry:" + route.Host
			if !entries[entryID] {
				entries[entryID] = true
				out.Nodes = append(out.Nodes, model.ServiceMapNode{ID: entryID, Kind: "entry", Tier: model.MapTierEntry, Name: route.Host,
					Status: model.ViewStatus{Tone: model.ToneUnknown, Code: model.ServiceUnknown}, NodeNames: []string{}})
			}
			edgeTier[target] = true
			out.Edges = append(out.Edges, model.ServiceMapEdge{Source: entryID, Target: target, Tone: model.ToneOK})
		}
	}

	status := map[string]model.ViewStatus{}
	for _, n := range topo.Nodes {
		node := model.ServiceMapNode{ID: n.Id, Name: n.Name, Namespace: n.Namespace, RPS: n.RPS, ErrorPct: round2((1 - n.SuccessRate) * 100), P95Ms: n.P95Ms,
			NodeNames: []string{}}
		if n.Type == "database" {
			node.Kind, node.Tier, node.Namespace = "database", model.MapTierData, ""
			node.Status = healthStatus(n.Status)
		} else {
			node.Kind, node.Tier = "service", model.MapTierApp
			if edgeTier[n.Id] {
				node.Tier = model.MapTierEdge
			}
			node.Status = ServiceStatus(risks[aiops.EntityKey(n.Namespace, "service", n.Name)])
			if i, ok := apmByID[n.Id]; ok {
				node.P95Ms = snap.OTel.APMServices[i].P95Ms // 与服务列表同一个口径（15 分钟窗口）
			}
			node.NodeNames = serviceNodeNames(snap, n.Namespace, n.Name)
		}
		status[n.Id] = node.Status
		out.Nodes = append(out.Nodes, node)
	}
	for _, e := range topo.Edges {
		tone := model.ToneOK
		if st := status[e.Target]; st.Code == model.ServiceSlow || st.Tone == model.ToneCrit {
			tone = st.Tone
		}
		out.Edges = append(out.Edges, model.ServiceMapEdge{Source: e.Source, Target: e.Target, RPS: e.RPS, TimeSharePct: e.TimeSharePct, Tone: tone})
	}
	out.Hosts = mapHosts(out.Nodes)
	tierOrder := map[string]int{model.MapTierEntry: 0, model.MapTierEdge: 1, model.MapTierApp: 2, model.MapTierData: 3}
	sort.SliceStable(out.Nodes, func(i, j int) bool {
		a, b := out.Nodes[i], out.Nodes[j]
		if tierOrder[a.Tier] != tierOrder[b.Tier] {
			return tierOrder[a.Tier] < tierOrder[b.Tier]
		}
		return a.Name < b.Name
	})
	return out
}

// serviceNodeNames 同名 K8s Service 选中的 Pod 落在哪些节点（排序、去重）；没有这个 Service 时为空数组
func serviceNodeNames(snap *cluster.ClusterSnapshot, namespace, name string) []string {
	out := []string{}
	for i := range snap.Services {
		svc := &snap.Services[i]
		if svc.Summary.Namespace != namespace || svc.Summary.Name != name || !isK8sService(svc) {
			continue
		}
		b := snap.SelectedBackends(svc)
		if b == nil {
			return out
		}
		seen := map[string]bool{}
		for _, ep := range b.Endpoints {
			if ep.NodeName != "" && !seen[ep.NodeName] {
				seen[ep.NodeName] = true
				out = append(out, ep.NodeName)
			}
		}
		sort.Strings(out)
		return out
	}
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
