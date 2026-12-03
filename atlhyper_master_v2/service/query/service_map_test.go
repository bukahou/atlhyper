package query

import (
	"testing"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

func TestServiceMap(t *testing.T) {
	snap := &cluster.ClusterSnapshot{
		Ingresses: []cluster.Ingress{{Summary: cluster.IngressSummary{Namespace: "shop", Name: "web"}, Spec: cluster.IngressSpec{Rules: []cluster.IngressRule{
			{Host: "shop.example.com", Paths: []cluster.IngressPath{{Path: "/", Backend: &cluster.IngressBackend{Service: &cluster.IngressServiceBackend{Name: "gateway"}}}, {Path: "/x", Backend: &cluster.IngressBackend{}}}},
			{Host: "ghost.example.com", Paths: []cluster.IngressPath{{Path: "/", Backend: &cluster.IngressBackend{Service: &cluster.IngressServiceBackend{Name: "not-traced"}}}}},
		}}}},
		OTel: &cluster.OTelSnapshot{
			APMServices: []apm.APMService{{Name: "gateway", Namespace: "shop", P95Ms: 120}},
			APMTopology: &apm.Topology{
				Nodes: []apm.TopologyNode{
					{Id: "shop/gateway", Name: "gateway", Namespace: "shop", Type: "service", SuccessRate: 1, P95Ms: 999},
					{Id: "shop/checkout", Name: "checkout", Namespace: "shop", Type: "service", SuccessRate: 0.9},
					{Id: "postgresql:inv", Name: "postgresql:inv", Type: "database", SuccessRate: 0.97, Status: model_v3.HealthStatusWarning},
				},
				Edges: []apm.TopologyEdge{
					{Source: "shop/gateway", Target: "shop/checkout", RPS: 5, TimeSharePct: 70},
					{Source: "shop/checkout", Target: "postgresql:inv", RPS: 9, TimeSharePct: 40},
				},
			},
		},
	}
	risks := map[string]*aiops.EntityRisk{aiops.EntityKey("shop", "service", "checkout"): {RiskLevel: "high", Signals: []aiops.RiskSignal{{}}}}
	m := serviceMap(snap, risks)
	tiers := map[string]string{}
	for _, n := range m.Nodes {
		tiers[n.ID] = n.Tier
	}
	if tiers["entry:shop.example.com"] != model.MapTierEntry || tiers["shop/gateway"] != model.MapTierEdge || tiers["shop/checkout"] != model.MapTierApp || tiers["postgresql:inv"] != model.MapTierData {
		t.Errorf("分层：%v", tiers)
	}
	if _, ok := tiers["entry:ghost.example.com"]; ok {
		t.Error("后端服务不在拓扑里的域名不画")
	}
	if m.Nodes[0].ID != "entry:shop.example.com" || m.Nodes[len(m.Nodes)-1].Tier != model.MapTierData {
		t.Errorf("按层排：%+v", m.Nodes)
	}
	for _, n := range m.Nodes {
		if n.ID == "shop/gateway" && n.P95Ms != 120 {
			t.Errorf("服务的 P95 取服务列表的口径：%v", n.P95Ms)
		}
		if n.ID == "postgresql:inv" && (n.Status.Tone != model.ToneWarn || n.Namespace != "") {
			t.Errorf("数据库按拓扑的健康：%+v", n)
		}
	}
	tones := map[string]model.Tone{}
	for _, e := range m.Edges {
		tones[e.Source+">"+e.Target] = e.Tone
	}
	if tones["shop/gateway>shop/checkout"] != model.ToneCrit || tones["entry:shop.example.com>shop/gateway"] != model.ToneOK || len(m.Edges) != 3 {
		t.Errorf("指向自己有异常的服务的线要亮：%v", tones)
	}
}

// Gateway API 集群：入口层取 Agent 合并好的路由（HTTPRoute），不只读 Ingress
func TestServiceMap_HTTPRouteEntries(t *testing.T) {
	snap := &cluster.ClusterSnapshot{
		Routes: []cluster.HostRoute{{Host: "api.example.com", Backends: []string{"shop/gateway"}}},
		OTel:   &cluster.OTelSnapshot{APMTopology: &apm.Topology{Nodes: []apm.TopologyNode{{Id: "shop/gateway", Name: "gateway", Namespace: "shop", Type: "service", SuccessRate: 1}}}},
	}
	m := serviceMap(snap, nil)
	if m.Nodes[0].ID != "entry:api.example.com" || len(m.Edges) != 1 || m.Edges[0].Target != "shop/gateway" {
		t.Errorf("%+v %+v", m.Nodes, m.Edges)
	}
}

// 进行中事件的源头：依赖图上标出源头，以及从入口一路调到源头的那几条线
func TestMarkIncidentPath(t *testing.T) {
	m := &model.ServiceMapView{
		Nodes: []model.ServiceMapNode{{ID: "entry:a.example.com"}, {ID: "shop/gateway"}, {ID: "shop/checkout"}, {ID: "shop/other"}, {ID: "postgresql:inv"}},
		Edges: []model.ServiceMapEdge{
			{Source: "entry:a.example.com", Target: "shop/gateway"},
			{Source: "shop/gateway", Target: "shop/checkout"},
			{Source: "shop/gateway", Target: "shop/other"},
			{Source: "shop/checkout", Target: "postgresql:inv"},
		},
	}
	markIncidentPath(m, map[string]string{"shop/checkout": "inc-1"})
	roots := map[string]string{}
	for _, n := range m.Nodes {
		if n.IncidentID != "" {
			roots[n.ID] = n.IncidentID
		}
	}
	if len(roots) != 1 || roots["shop/checkout"] != "inc-1" {
		t.Errorf("源头：%v", roots)
	}
	var path []string
	for _, e := range m.Edges {
		if e.OnIncidentPath {
			path = append(path, e.Source+">"+e.Target)
		}
	}
	if len(path) != 2 || path[0] != "entry:a.example.com>shop/gateway" || path[1] != "shop/gateway>shop/checkout" {
		t.Errorf("出事的那条路径（入口一路到源头，不含源头往下的）：%v", path)
	}
}

// 每个服务带上 Pod 落在哪些节点（按 Service 选择器认 Pod），并按节点归组：有异常的服务多的节点在前
func TestServiceMap_Hosts(t *testing.T) {
	snap := &cluster.ClusterSnapshot{
		Services: []cluster.Service{
			{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "web"}, Selector: map[string]string{"app": "web"}},
			{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "api"}, Selector: map[string]string{"app": "api"}},
		},
		Pods: []cluster.Pod{
			{Summary: cluster.PodSummary{Namespace: "shop", Name: "web-1", NodeName: "n2"}, Labels: map[string]string{"app": "web"}},
			{Summary: cluster.PodSummary{Namespace: "shop", Name: "web-2", NodeName: "n1"}, Labels: map[string]string{"app": "web"}},
			{Summary: cluster.PodSummary{Namespace: "shop", Name: "api-1", NodeName: "n1"}, Labels: map[string]string{"app": "api"}},
		},
		OTel: &cluster.OTelSnapshot{APMTopology: &apm.Topology{Nodes: []apm.TopologyNode{
			{Id: "shop/web", Name: "web", Namespace: "shop", Type: "service"},
			{Id: "shop/api", Name: "api", Namespace: "shop", Type: "service"},
			{Id: "postgresql:orders", Name: "orders", Type: "database"},
		}}},
	}
	risks := map[string]*aiops.EntityRisk{aiops.EntityKey("shop", "service", "api"): {RFinal: 0.9, RiskLevel: "critical"}}
	v := serviceMap(snap, risks)
	nodes := map[string][]string{}
	for _, n := range v.Nodes {
		nodes[n.ID] = n.NodeNames
	}
	if got := nodes["shop/web"]; len(got) != 2 || got[0] != "n1" || got[1] != "n2" {
		t.Errorf("web 落在 n1、n2（排序）：%v", got)
	}
	if got := nodes["postgresql:orders"]; got == nil || len(got) != 0 {
		t.Errorf("数据库没有节点：空数组 %v", got)
	}
	if len(v.Hosts) != 2 || v.Hosts[0].Node != "n1" || len(v.Hosts[0].ServiceIDs) != 2 || v.Hosts[0].Troubled != 1 || v.Hosts[1].Node != "n2" {
		t.Errorf("按节点归组、有异常的多的在前：%+v", v.Hosts)
	}
}

// 链路服务名与 K8s 对象名不同（如带 -dev 后缀），但链路里标了 Deployment：照样带出节点
func TestServiceMap_HostsByTracedWorkload(t *testing.T) {
	snap := &cluster.ClusterSnapshot{
		ReplicaSets: []cluster.ReplicaSet{{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "gateway-1", OwnerKind: "Deployment", OwnerName: "gateway"}}},
		Pods:        []cluster.Pod{{Summary: cluster.PodSummary{Namespace: "shop", Name: "gateway-1-a", NodeName: "n3", OwnerKind: "ReplicaSet", OwnerName: "gateway-1"}}},
		OTel: &cluster.OTelSnapshot{
			APMServices: []apm.APMService{{Name: "gateway-dev", Namespace: "shop", Workload: "gateway"}},
			APMTopology: &apm.Topology{Nodes: []apm.TopologyNode{{Id: "shop/gateway-dev", Name: "gateway-dev", Namespace: "shop", Type: "service"}}},
		},
	}
	v := serviceMap(snap, nil)
	if len(v.Nodes) != 1 || len(v.Nodes[0].NodeNames) != 1 || v.Nodes[0].NodeNames[0] != "n3" {
		t.Errorf("按链路里标的 Deployment 找到节点：%+v", v.Nodes)
	}
}
