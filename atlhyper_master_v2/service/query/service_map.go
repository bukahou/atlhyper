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
func (q *ServicesQuery) GetServiceMap(ctx context.Context, clusterID string) (*model.ServiceMapView, error) {
	snap, err := q.store.GetSnapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	if snap.OTel == nil || snap.OTel.APMTopology == nil {
		return &model.ServiceMapView{Nodes: []model.ServiceMapNode{}, Edges: []model.ServiceMapEdge{}}, nil
	}
	risks := map[string]*aiops.EntityRisk{}
	if q.aiopsEngine != nil {
		for _, r := range q.aiopsEngine.GetEntityRisks(clusterID, "", 0) {
			risks[r.EntityKey] = r
		}
	}
	return serviceMap(snap, risks), nil
}

func serviceMap(snap *cluster.ClusterSnapshot, risks map[string]*aiops.EntityRisk) *model.ServiceMapView {
	topo := snap.OTel.APMTopology
	out := &model.ServiceMapView{Nodes: []model.ServiceMapNode{}, Edges: []model.ServiceMapEdge{}}
	apmByID := map[string]int{}
	for i := range snap.OTel.APMServices {
		a := &snap.OTel.APMServices[i]
		apmByID[a.Namespace+"/"+a.Name] = i
	}

	// 入口：Ingress 的域名 → 后端服务（只连到拓扑里有的服务）
	inTopo := map[string]bool{}
	for _, n := range topo.Nodes {
		inTopo[n.Id] = true
	}
	edgeTier := map[string]bool{}
	entries := map[string]bool{}
	for i := range snap.Ingresses {
		ing := &snap.Ingresses[i]
		for _, rule := range ing.Spec.Rules {
			if rule.Host == "" {
				continue
			}
			for _, p := range rule.Paths {
				if p.Backend == nil || p.Backend.Service == nil {
					continue
				}
				target := ing.Summary.Namespace + "/" + p.Backend.Service.Name
				if !inTopo[target] {
					continue
				}
				entryID := "entry:" + rule.Host
				if !entries[entryID] {
					entries[entryID] = true
					out.Nodes = append(out.Nodes, model.ServiceMapNode{ID: entryID, Kind: "entry", Tier: model.MapTierEntry, Name: rule.Host,
						Status: model.ViewStatus{Tone: model.ToneUnknown, Code: model.ServiceUnknown}})
				}
				edgeTier[target] = true
				out.Edges = append(out.Edges, model.ServiceMapEdge{Source: entryID, Target: target, Tone: model.ToneOK})
			}
		}
	}

	status := map[string]model.ViewStatus{}
	for _, n := range topo.Nodes {
		node := model.ServiceMapNode{ID: n.Id, Name: n.Name, Namespace: n.Namespace, RPS: n.RPS, ErrorPct: round2((1 - n.SuccessRate) * 100), P95Ms: n.P95Ms}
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
