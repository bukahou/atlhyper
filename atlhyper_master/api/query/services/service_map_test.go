package services

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/api/query/querytest"
	"AtlHyper/atlhyper_master/api/query/sloview"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
	"AtlHyper/model/kube"
	slomodel "AtlHyper/model/slo"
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
					{Id: "postgresql:inv", Name: "postgresql:inv", Type: "database", SuccessRate: 0.97, Status: kube.HealthStatusWarning},
				},
				Edges: []apm.TopologyEdge{
					{Source: "shop/gateway", Target: "shop/checkout", RPS: 5, TimeSharePct: 70},
					{Source: "shop/checkout", Target: "postgresql:inv", RPS: 9, TimeSharePct: 40, CallCount: 1000, ErrorRate: 0.03},
				},
			},
		},
	}
	risks := map[string]*aiops.EntityRisk{aiops.EntityKey("shop", "service", "checkout"): {RiskLevel: "high", Signals: []aiops.RiskSignal{{}}}}
	m := serviceMap(snap, risks, nil)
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
	m := serviceMap(snap, nil, nil)
	if m.Nodes[0].ID != "entry:api.example.com" || len(m.Edges) != 1 || m.Edges[0].Target != "shop/gateway" {
		t.Errorf("%+v %+v", m.Nodes, m.Edges)
	}
}

// 入口节点的状态：最近 5 分钟这个域名各后端的错误率与 P95 对它的 SLO 目标（与服务节点一样说「现在」）；
// 没有这 5 分钟的数据、或目标没读到时为未知
func TestServiceMap_EntryStatusBySLO(t *testing.T) {
	snap := &cluster.ClusterSnapshot{
		Routes: []cluster.HostRoute{
			{Host: "errors.example.com", Backends: []string{"shop/gateway"}},
			{Host: "slow.example.com", Backends: []string{"shop/web"}},
			{Host: "fine.example.com", Backends: []string{"shop/api"}},
			{Host: "idle.example.com", Backends: []string{"shop/admin"}},
		},
		OTel: &cluster.OTelSnapshot{
			APMTopology: &apm.Topology{Nodes: []apm.TopologyNode{
				{Id: "shop/gateway", Name: "gateway", Namespace: "shop", Type: "service", SuccessRate: 1},
				{Id: "shop/web", Name: "web", Namespace: "shop", Type: "service", SuccessRate: 1},
				{Id: "shop/api", Name: "api", Namespace: "shop", Type: "service", SuccessRate: 1},
				{Id: "shop/admin", Name: "admin", Namespace: "shop", Type: "service", SuccessRate: 1},
			}},
			SLOIngress: []slomodel.IngressSLO{
				{ServiceKey: "shop/gateway", TotalRequests: 1000, TotalErrors: 50, P95Ms: 100},
				{ServiceKey: "shop/web", TotalRequests: 1000, P95Ms: 900},
				{ServiceKey: "shop/api", TotalRequests: 1000, P95Ms: 80},
			},
		},
	}
	judge := sloview.NewEntryJudge(snap.OTel.SLOIngress, []model.SLOTargetResponse{{Host: "fine.example.com", AvailabilityTarget: 99, P95LatencyTarget: 100}})
	status := func(m *model.ServiceMapView) map[string]model.ViewStatus {
		out := map[string]model.ViewStatus{}
		for _, n := range m.Nodes {
			if n.Kind == "entry" {
				out[n.Name] = n.Status
			}
		}
		return out
	}
	got := status(serviceMap(snap, nil, judge))
	want := map[string]model.ViewStatus{
		"errors.example.com": {Tone: model.ToneCrit, Code: model.EntryErrorsOverTarget},
		"slow.example.com":   {Tone: model.ToneWarn, Code: model.EntrySlowOverTarget},
		"fine.example.com":   {Tone: model.ToneOK, Code: model.ServiceOK},
		"idle.example.com":   {Tone: model.ToneUnknown, Code: model.ServiceUnknown},
	}
	for host, w := range want {
		if got[host] != w {
			t.Errorf("%s：%+v，want %+v", host, got[host], w)
		}
	}
	for host, st := range status(serviceMap(snap, nil, nil)) {
		if st.Code != model.ServiceUnknown {
			t.Errorf("目标没读到时入口一律未知：%s %+v", host, st)
		}
	}
}

// 进行中事件的源头：依赖图上标出源头，以及从入口一路调到源头的那几条线
// 数据库只失败了两三次（夜里请求少，比例一下就很高）：方块与线都照正常画
func TestServiceMap_DatabaseFewFailures(t *testing.T) {
	status := func(calls int64, rate float64) (model.Tone, model.Tone) {
		m := serviceMap(&cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{APMTopology: &apm.Topology{
			Nodes: []apm.TopologyNode{
				{Id: "shop/checkout", Name: "checkout", Namespace: "shop", Type: "service", SuccessRate: 1},
				{Id: "postgresql:inv", Name: "postgresql:inv", Type: "database", SuccessRate: 1 - rate, Status: apm.NodeStatusOf(1 - rate)},
			},
			Edges: []apm.TopologyEdge{{Source: "shop/checkout", Target: "postgresql:inv", CallCount: calls, ErrorRate: rate}},
		}}}, nil, nil)
		return m.Nodes[1].Status.Tone, m.Edges[0].Tone
	}
	if node, line := status(20, 0.1); node != model.ToneOK || line != model.ToneOK {
		t.Errorf("20 次里失败 2 次：方块 %s，线 %s", node, line)
	}
	if node, line := status(100, 0.1); node != model.ToneCrit || line != model.ToneCrit {
		t.Errorf("100 次里失败 10 次：方块 %s，线 %s", node, line)
	}
}

// 源头落在它身上的事件还没好、眼下风险分不高的服务：图上的方块与服务清单一样写「还没好」
func TestMarkIncidentPath_OpenIncidentIsNotOK(t *testing.T) {
	m := &model.ServiceMapView{Nodes: []model.ServiceMapNode{
		{ID: "shop/checkout", Kind: "service", Status: model.ViewStatus{Tone: model.ToneOK, Code: model.ServiceOK}},
		{ID: "shop/web", Kind: "service", Status: model.ViewStatus{Tone: model.ToneCrit, Code: model.ServiceSlow}},
	}}
	markIncidentPath(m, map[string]string{"shop/checkout": "inc-1", "shop/web": "inc-2"})
	if m.Nodes[0].Status.Code != model.ServiceOpenIncident || m.Nodes[0].Status.Tone != model.ToneWarn || m.Nodes[1].Status.Code != model.ServiceSlow {
		t.Errorf("%+v", m.Nodes)
	}
}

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
	v := serviceMap(snap, risks, nil)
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
		ReplicaSets: []cluster.ReplicaSet{{CommonMeta: kube.CommonMeta{Namespace: "shop", Name: "gateway-1", OwnerKind: "Deployment", OwnerName: "gateway"}}},
		Pods:        []cluster.Pod{{Summary: cluster.PodSummary{Namespace: "shop", Name: "gateway-1-a", NodeName: "n3", OwnerKind: "ReplicaSet", OwnerName: "gateway-1"}}},
		OTel: &cluster.OTelSnapshot{
			APMServices: []apm.APMService{{Name: "gateway-dev", Namespace: "shop", Workload: "gateway"}},
			APMTopology: &apm.Topology{Nodes: []apm.TopologyNode{{Id: "shop/gateway-dev", Name: "gateway-dev", Namespace: "shop", Type: "service"}}},
		},
	}
	v := serviceMap(snap, nil, nil)
	if len(v.Nodes) != 1 || len(v.Nodes[0].NodeNames) != 1 || v.Nodes[0].NodeNames[0] != "n3" {
		t.Errorf("按链路里标的 Deployment 找到节点：%+v", v.Nodes)
	}
}

// 业务层按调用深度分列：没有别的业务服务调用它的在第 1 列，往后每被调一层右移一列（取最长的那条链）；成环的边不算；
// 最多 4 列；入口、网关与前端、数据为 0
func TestServiceMap_AppDepth(t *testing.T) {
	node := func(id string) apm.TopologyNode {
		return apm.TopologyNode{Id: "shop/" + id, Name: id, Namespace: "shop", Type: "service", SuccessRate: 1}
	}
	edge := func(a, b string) apm.TopologyEdge { return apm.TopologyEdge{Source: "shop/" + a, Target: "shop/" + b} }
	snap := &cluster.ClusterSnapshot{
		Ingresses: []cluster.Ingress{{Summary: cluster.IngressSummary{Namespace: "shop", Name: "web"}, Spec: cluster.IngressSpec{Rules: []cluster.IngressRule{
			{Host: "shop.example.com", Paths: []cluster.IngressPath{{Path: "/", Backend: &cluster.IngressBackend{Service: &cluster.IngressServiceBackend{Name: "gateway"}}}}},
		}}}},
		OTel: &cluster.OTelSnapshot{APMTopology: &apm.Topology{
			Nodes: []apm.TopologyNode{node("gateway"), node("checkout"), node("auth"), node("cart"), node("pricing"), node("tax"), node("rates"), node("fx"), node("worker"), node("ping"), node("pong"),
				{Id: "postgresql:inv", Name: "postgresql:inv", Type: "database", SuccessRate: 1}},
			Edges: []apm.TopologyEdge{
				edge("gateway", "checkout"), edge("gateway", "auth"),
				edge("checkout", "cart"), edge("checkout", "auth"), // auth 既被网关调、又被 checkout 调：取长的那条 → 第 2 列
				edge("cart", "pricing"), edge("pricing", "tax"), edge("tax", "rates"), edge("rates", "fx"), // 第 3、4、5、6 → 4 封顶
				edge("worker", "ping"), edge("ping", "pong"), edge("pong", "ping"), // 没人调的 worker 在第 1 列；ping ↔ pong 成环
				{Source: "shop/cart", Target: "postgresql:inv"},
			},
		}},
	}
	depth := map[string]int{}
	for _, n := range serviceMap(snap, nil, nil).Nodes {
		depth[n.Name] = n.Depth
	}
	want := map[string]int{"shop.example.com": 0, "gateway": 0, "checkout": 1, "auth": 2, "cart": 2, "pricing": 3, "tax": 4, "rates": 4, "fx": 4,
		"worker": 1, "ping": 2, "pong": 3, "postgresql:inv": 0}
	for name, d := range want {
		if depth[name] != d {
			t.Errorf("%s：第 %d 列，期望 %d（全部：%v）", name, depth[name], d, depth)
		}
	}
}

// 线读合成的调用边：被调方这段时间没有自己的段（没起来）时补上它的方块并连上线，两边对不上时线标出问题
func TestServiceMap_CallerSideCalleeDown(t *testing.T) {
	now := time.Now()
	snap := &cluster.ClusterSnapshot{
		FetchedAt: now,
		Services:  []cluster.Service{{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "checkout"}}},
		OTel: &cluster.OTelSnapshot{
			ServiceWorkloads: []apm.ServiceWorkload{{Namespace: "shop", Service: "checkout", LastSeen: now.Add(-time.Hour)}},
			APMTopology: &apm.Topology{
				Nodes:       []apm.TopologyNode{{Id: "shop/gateway", Name: "gateway", Namespace: "shop", Type: "service", SuccessRate: 1}},
				CallerSide:  true,
				CallerEdges: []apm.CallerEdge{{Namespace: "shop", Service: "gateway", PeerHost: "checkout", Calls: 30, Errors: 30, RPS: 0.3}},
			},
		},
	}
	m := serviceMap(snap, nil, nil)
	var down *model.ServiceMapNode
	for i := range m.Nodes {
		if m.Nodes[i].ID == "shop/checkout" {
			down = &m.Nodes[i]
		}
	}
	if down == nil || down.Kind != "service" || down.Name != "checkout" {
		t.Fatalf("补上被调方的方块：%+v", m.Nodes)
	}
	if len(m.Edges) != 1 || m.Edges[0].Source != "shop/gateway" || m.Edges[0].Target != "shop/checkout" || m.Edges[0].Tone != model.ToneCrit {
		t.Errorf("线：%+v", m.Edges)
	}
}

// 两个命名空间里同名、环境不同的服务：图上是两块，各自标出靠环境分开；名字唯一的、数据库不标
func TestServiceMap_SameNameDistinguished(t *testing.T) {
	snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{APMTopology: &apm.Topology{
		Nodes: []apm.TopologyNode{
			{Id: apm.ServiceNodeID("shop-dev", "library", "dev"), Name: "library", Namespace: "shop-dev", Environment: "dev", Type: "service", SuccessRate: 1},
			{Id: apm.ServiceNodeID("shop", "library", "prod"), Name: "library", Namespace: "shop", Environment: "prod", Type: "service", SuccessRate: 1},
			{Id: "shop/gateway", Name: "gateway", Namespace: "shop", Type: "service", SuccessRate: 1},
			{Id: "postgresql:inv", Name: "postgresql:inv", Type: "database", SuccessRate: 1},
		},
		Edges: []apm.TopologyEdge{{Source: "shop/gateway", Target: apm.ServiceNodeID("shop", "library", "prod")}},
	}}}
	got := map[string]string{}
	for _, n := range serviceMap(snap, nil, nil).Nodes {
		got[n.ID] = n.DistinguishBy
	}
	want := map[string]string{
		apm.ServiceNodeID("shop-dev", "library", "dev"): model.DistinguishEnvironment,
		apm.ServiceNodeID("shop", "library", "prod"):    model.DistinguishEnvironment,
		"shop/gateway": "", "postgresql:inv": "",
	}
	for id, by := range want {
		if got[id] != by {
			t.Errorf("%s：%q，期望 %q（全部：%v）", id, got[id], by, got)
		}
	}
}

// 入口状态按多长一段算随响应给（与 Agent 查入口「现在」的读数同一个常量）；没有拓扑数据时也给
func TestGetServiceMap_EntryWindow(t *testing.T) {
	withTopology := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{APMTopology: &apm.Topology{}}}
	for name, snap := range map[string]*cluster.ClusterSnapshot{"有拓扑": withTopology, "没有拓扑": {OTel: &cluster.OTelSnapshot{}}} {
		q := NewServicesQuery(&querytest.MockStoreForOverview{Snapshots: map[string]*cluster.ClusterSnapshot{"c1": snap}}, nil)
		m, err := q.GetServiceMap(t.Context(), "c1", nil)
		if err != nil || m == nil {
			t.Fatalf("%s：%v %v", name, m, err)
		}
		if want := int(slomodel.IngressRecentWindow.Seconds()); m.EntryWindowSeconds != want || want == 0 {
			t.Errorf("%s：entryWindowSeconds = %d，want %d", name, m.EntryWindowSeconds, want)
		}
	}
}

// 库名是程序随机起的数据库另给写得明白的一份（系统、编号的前几位）；库名正常的不给
func TestServiceMap_RandomDatabase(t *testing.T) {
	snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{APMTopology: &apm.Topology{Nodes: []apm.TopologyNode{
		{Id: "h2:0a1b2c3d-0000-4000-8000-000000000001", Name: "h2:0a1b2c3d-0000-4000-8000-000000000001", Type: "database"},
		{Id: "mysql:orders", Name: "mysql:orders", Type: "database"},
	}}}}
	got := map[string]*model.RandomDatabase{}
	for _, n := range serviceMap(snap, nil, nil).Nodes {
		got[n.Name] = n.RandomDatabase
	}
	if r := got["h2:0a1b2c3d-0000-4000-8000-000000000001"]; r == nil || r.System != "h2" || r.Short != "0a1b2c3d" {
		t.Errorf("随机库名：%+v", r)
	}
	if got["mysql:orders"] != nil {
		t.Errorf("正常的库名不另给：%+v", got["mysql:orders"])
	}
}
