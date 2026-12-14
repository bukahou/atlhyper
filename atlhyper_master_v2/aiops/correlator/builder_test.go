// atlhyper_master_v2/aiops/correlator/builder_test.go
package correlator

import (
	"strings"
	"testing"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/log"
	"AtlHyper/model_v3/slo"
)

func TestBuildFromSnapshot_Empty(t *testing.T) {
	snap := &cluster.ClusterSnapshot{}
	graph := BuildFromSnapshot("test-cluster", snap, snap.OTel, nil)

	if graph == nil {
		t.Fatal("graph should not be nil")
	}
	if graph.ClusterID != "test-cluster" {
		t.Fatalf("want clusterID=test-cluster, got %s", graph.ClusterID)
	}
	if len(graph.Nodes) != 0 {
		t.Fatalf("empty snapshot should produce 0 nodes, got %d", len(graph.Nodes))
	}
	if len(graph.Edges) != 0 {
		t.Fatalf("empty snapshot should produce 0 edges, got %d", len(graph.Edges))
	}
}

func TestBuildFromSnapshot_PodToNode(t *testing.T) {
	snap := &cluster.ClusterSnapshot{
		Pods: []cluster.Pod{
			{
				Summary: cluster.PodSummary{
					Name:      "api-server-abc",
					Namespace: "default",
					NodeName:  "worker-1",
				},
				Labels: map[string]string{"app": "api"},
			},
		},
		Nodes: []cluster.Node{
			{
				Summary: cluster.NodeSummary{Name: "worker-1"},
			},
		},
	}

	graph := BuildFromSnapshot("test", snap, snap.OTel, nil)

	// 应有 pod + node 节点
	if len(graph.Nodes) < 2 {
		t.Fatalf("should have at least 2 nodes (pod+node), got %d", len(graph.Nodes))
	}

	// 检查 runs_on 边
	found := false
	for _, edge := range graph.Edges {
		if edge.Type == "runs_on" && edge.To == "_cluster/node/worker-1" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("should have runs_on edge from pod to node")
	}
}

func TestBuildFromSnapshot_ServiceSelectsPod(t *testing.T) {
	snap := &cluster.ClusterSnapshot{
		Services: []cluster.Service{
			{
				Summary:  cluster.ServiceSummary{Name: "api-svc", Namespace: "default"},
				Selector: map[string]string{"app": "api"},
			},
		},
		Pods: []cluster.Pod{
			{
				Summary: cluster.PodSummary{Name: "api-pod-1", Namespace: "default"},
				Labels:  map[string]string{"app": "api", "version": "v1"},
			},
			{
				Summary: cluster.PodSummary{Name: "other-pod", Namespace: "default"},
				Labels:  map[string]string{"app": "other"},
			},
		},
	}

	graph := BuildFromSnapshot("test", snap, snap.OTel, nil)

	// 应有 selects 边从 service 到匹配的 pod
	selectsEdges := 0
	for _, edge := range graph.Edges {
		if edge.Type == "selects" {
			selectsEdges++
			if edge.From != "default/service/api-svc" {
				t.Fatalf("selects edge from should be service, got %s", edge.From)
			}
			if edge.To != "default/pod/api-pod-1" {
				t.Fatalf("selects edge to should be matching pod, got %s", edge.To)
			}
		}
	}
	if selectsEdges != 1 {
		t.Fatalf("should have exactly 1 selects edge, got %d", selectsEdges)
	}
}

func TestBuildFromSnapshot_IngressRoutesToService(t *testing.T) {
	snap := &cluster.ClusterSnapshot{
		Ingresses: []cluster.Ingress{
			{
				Summary: cluster.IngressSummary{Name: "my-ingress", Namespace: "default"},
				Spec: cluster.IngressSpec{
					Rules: []cluster.IngressRule{
						{
							Host: "api.example.com",
							Paths: []cluster.IngressPath{
								{
									Path: "/",
									Backend: &cluster.IngressBackend{
										Service: &cluster.IngressServiceBackend{
											Name:       "api-svc",
											PortNumber: 80,
										},
									},
								},
							},
						},
					},
				},
			},
		},
		Services: []cluster.Service{
			{
				Summary: cluster.ServiceSummary{Name: "api-svc", Namespace: "default"},
			},
		},
	}

	graph := BuildFromSnapshot("test", snap, snap.OTel, nil)

	// 检查 routes_to 边: ingress 节点 key 使用 ingress 资源名而非 host
	found := false
	for _, edge := range graph.Edges {
		if edge.Type == "routes_to" {
			found = true
			if edge.From != "default/ingress/my-ingress" {
				t.Fatalf("routes_to edge from should be ingress resource key, got %s", edge.From)
			}
			if edge.To != "default/service/api-svc" {
				t.Fatalf("routes_to edge to should be service, got %s", edge.To)
			}
		}
	}
	if !found {
		t.Fatal("should have routes_to edge from ingress to service")
	}
}

// ==================== Enhanced: APM 拓扑边 ====================

func TestBuildFromSnapshot_APMTopologyEdges(t *testing.T) {
	otel := &cluster.OTelSnapshot{
		APMTopology: &apm.Topology{
			Nodes: []apm.TopologyNode{
				{Id: "api-gateway", Name: "api-gateway", Namespace: "default"},
				{Id: "user-svc", Name: "user-svc", Namespace: "default"},
			},
			Edges: []apm.TopologyEdge{
				{Source: "api-gateway", Target: "user-svc", CallCount: 1000, AvgMs: 50, ErrorRate: 0.02},
			},
		},
	}
	snap := &cluster.ClusterSnapshot{}
	graph := BuildFromSnapshot("test", snap, otel, nil)

	// 检查 calls 边
	found := false
	for _, edge := range graph.Edges {
		if edge.Type == "calls" {
			found = true
			if edge.From != "default/service/api-gateway" {
				t.Fatalf("APM calls edge from should be src service, got %s", edge.From)
			}
			if edge.To != "default/service/user-svc" {
				t.Fatalf("APM calls edge to should be dst service, got %s", edge.To)
			}
		}
	}
	if !found {
		t.Fatal("should have calls edge from APM topology")
	}
}

// Agent 实际产出的拓扑：服务节点 Id 是「命名空间/服务名」，数据库节点 Id 是「系统:库名」。
// calls 边的两端要还原成服务实体键（与服务指标同一拼法），⛔ 不把整个 Id 当服务名；
// 数据库不是服务实体，⛔ 不当成集群级服务加进图里
func TestBuildFromSnapshot_APMTopologyEdgesUseServiceEntityKeys(t *testing.T) {
	otel := &cluster.OTelSnapshot{
		APMTopology: &apm.Topology{
			Nodes: []apm.TopologyNode{
				{Id: "shop/checkout", Name: "checkout", Namespace: "shop", Type: "service"},
				{Id: "shop/payment", Name: "payment", Namespace: "shop", Type: "service"},
				{Id: "postgresql:orders", Name: "postgresql:orders", Type: "database"},
			},
			Edges: []apm.TopologyEdge{
				{Source: "shop/checkout", Target: "shop/payment", CallCount: 10},
				{Source: "shop/checkout", Target: "postgresql:orders", CallCount: 5},
			},
		},
	}
	graph := BuildFromSnapshot("test", &cluster.ClusterSnapshot{}, otel, nil)

	wantFrom := aiops.EntityKey("shop", "service", "checkout") // 与 APM / 日志服务指标同一拼法
	wantTo := aiops.EntityKey("shop", "service", "payment")
	var calls []string
	for _, edge := range graph.Edges {
		if edge.Type == "calls" {
			calls = append(calls, edge.From+" -> "+edge.To)
		}
	}
	if len(calls) != 1 || calls[0] != wantFrom+" -> "+wantTo {
		t.Fatalf("calls 边 = %v, want [%s -> %s]", calls, wantFrom, wantTo)
	}
	for key := range graph.Nodes {
		if strings.Contains(key, "postgresql") || strings.Count(key, "/") != 2 {
			t.Errorf("图里不应有节点 %q（数据库或把 Id 当名字拼出的键）", key)
		}
	}
}

func TestBuildFromSnapshot_NilOTel(t *testing.T) {
	snap := &cluster.ClusterSnapshot{
		Pods: []cluster.Pod{
			{Summary: cluster.PodSummary{Name: "pod-1", Namespace: "default", NodeName: "node-1"}},
		},
		Nodes: []cluster.Node{
			{Summary: cluster.NodeSummary{Name: "node-1"}},
		},
	}
	graph := BuildFromSnapshot("test", snap, nil, nil)

	// 不 panic，且 K8s 边仍正常
	if graph == nil {
		t.Fatal("graph should not be nil")
	}
	runsOnFound := false
	for _, edge := range graph.Edges {
		if edge.Type == "runs_on" {
			runsOnFound = true
		}
		if edge.Type == "calls" {
			t.Fatal("nil otel should not produce calls edges")
		}
	}
	if !runsOnFound {
		t.Fatal("should have runs_on edge even with nil otel")
	}
}

func TestBuildFromSnapshot_LogsGlobalNode(t *testing.T) {
	snap := &cluster.ClusterSnapshot{}
	otel := &cluster.OTelSnapshot{
		LogsSummary: &log.Summary{
			SeverityCounts: map[string]int64{"ERROR": 100},
		},
	}
	graph := BuildFromSnapshot("test", snap, otel, nil)

	logsKey := "_cluster/logs/global"
	found := false
	for _, n := range graph.Nodes {
		if n.Key == logsKey && n.Type == "logs" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("expected logs/global virtual node in dependency graph")
	}
}

func TestBuildFromSnapshot_NoLogsNodeWhenNilSummary(t *testing.T) {
	snap := &cluster.ClusterSnapshot{}
	otel := &cluster.OTelSnapshot{LogsSummary: nil}
	graph := BuildFromSnapshot("test", snap, otel, nil)

	for _, n := range graph.Nodes {
		if n.Type == "logs" {
			t.Fatal("should not have logs node when LogsSummary is nil")
		}
	}
}

// 入口（SLO）数据按服务标识 namespace/service 上报：入口实体落在该服务的命名空间里，并连到那个服务，
// 入口的异常才能沿依赖图传到后端（此前键是 _cluster/ingress/<标识>，图里没有任何边连到它）
func TestBuildFromSnapshot_SLOIngressRoutesToService(t *testing.T) {
	otel := &cluster.OTelSnapshot{SLOIngress: []slo.IngressSLO{{ServiceKey: "shop/web"}}}
	g := BuildFromSnapshot("c1", &cluster.ClusterSnapshot{}, otel, nil)

	ingKey := aiops.IngressEntityKey("shop/web")
	if ingKey != "shop/ingress/web" {
		t.Fatalf("入口实体键 = %q, want shop/ingress/web", ingKey)
	}
	if n := g.Nodes[ingKey]; n == nil || n.Type != "ingress" || n.Namespace != "shop" || n.Name != "web" {
		t.Fatalf("入口节点 = %+v", n)
	}
	found := false
	for _, e := range g.Edges {
		if e.From == ingKey && e.To == "shop/service/web" && e.Type == "routes_to" {
			found = true
		}
	}
	if !found {
		t.Error("入口应有一条 routes_to 边连到 shop/service/web")
	}
}

// K8s Service 名与链路名不同时，K8s Service 的边（选中的 Pod、Ingress 对象与入口转给它）挂到链路名的实体上；
// 几个 K8s Service 并到同一个实体时 selects 边不重复
func TestBuildFromSnapshot_MergesK8sServicesIntoTracedName(t *testing.T) {
	snap := &cluster.ClusterSnapshot{
		Pods: []cluster.Pod{{Summary: cluster.PodSummary{Namespace: "shop", Name: "gateway-a"}, Labels: map[string]string{"app": "gateway"}}},
		Services: []cluster.Service{
			{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "gateway"}, Selector: map[string]string{"app": "gateway"}},
			{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "gateway-headless"}, Selector: map[string]string{"app": "gateway"}},
			{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "redis"}, Selector: map[string]string{"app": "redis"}},
		},
		Ingresses: []cluster.Ingress{{
			Summary: cluster.IngressSummary{Namespace: "shop", Name: "web"},
			Spec: cluster.IngressSpec{Rules: []cluster.IngressRule{{Paths: []cluster.IngressPath{
				{Path: "/", Backend: &cluster.IngressBackend{Service: &cluster.IngressServiceBackend{Name: "gateway"}}},
			}}}},
		}},
	}
	otel := &cluster.OTelSnapshot{SLOIngress: []slo.IngressSLO{{ServiceKey: "shop/gateway"}}}
	names := aiops.ServiceEntityNames{"shop/gateway": "gateway-dev", "shop/gateway-headless": "gateway-dev"}

	g := BuildFromSnapshot("c1", snap, otel, names)

	for _, gone := range []string{"shop/service/gateway", "shop/service/gateway-headless"} {
		if g.Nodes[gone] != nil {
			t.Errorf("K8s Service 名的实体不应单独存在：%s", gone)
		}
	}
	if n := g.Nodes["shop/service/gateway-dev"]; n == nil || n.Name != "gateway-dev" || n.Namespace != "shop" || n.Type != "service" {
		t.Errorf("链路名实体：%+v", n)
	}
	if g.Nodes["shop/service/redis"] == nil {
		t.Error("对不上的 K8s Service 仍按 K8s 名成实体")
	}
	if g.Nodes["shop/ingress/gateway"] == nil {
		t.Error("入口实体的键不变（仍按 K8s 名）")
	}
	counts := map[string]int{}
	for _, e := range g.Edges {
		counts[e.From+" -"+e.Type+"-> "+e.To]++
	}
	for edge, want := range map[string]int{
		"shop/service/gateway-dev -selects-> shop/pod/gateway-a":     1,
		"shop/ingress/web -routes_to-> shop/service/gateway-dev":     1,
		"shop/ingress/gateway -routes_to-> shop/service/gateway-dev": 1,
	} {
		if counts[edge] != want {
			t.Errorf("%s 出现 %d 次, want %d（全部边：%v）", edge, counts[edge], want, counts)
		}
	}
}

// 没有要合并的（名字都相同）时与不合并一模一样
func TestBuildFromSnapshot_EmptyNamesSameGraph(t *testing.T) {
	snap := &cluster.ClusterSnapshot{
		Pods:     []cluster.Pod{{Summary: cluster.PodSummary{Namespace: "shop", Name: "gateway-a", NodeName: "n1"}, Labels: map[string]string{"app": "gateway"}}},
		Services: []cluster.Service{{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "gateway"}, Selector: map[string]string{"app": "gateway"}}},
	}
	otel := &cluster.OTelSnapshot{SLOIngress: []slo.IngressSLO{{ServiceKey: "shop/gateway"}}}
	if a, b := Fingerprint(BuildFromSnapshot("c1", snap, otel, nil)), Fingerprint(BuildFromSnapshot("c1", snap, otel, aiops.ServiceEntityNames{})); a != b {
		t.Errorf("指纹不同：%s / %s", a, b)
	}
}

// 依赖图的调用边读合成的调用边（callgraph）：被调方这段时间没有自己的段（没起来）时，调用方记的出站段照样连出这条边；
// 同名服务在不同命名空间各是各的实体；认不出的对端不连边
func TestBuildFromSnapshot_CallerEdgeWhenCalleeHasNoSpans(t *testing.T) {
	snap := &cluster.ClusterSnapshot{Services: []cluster.Service{
		{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "checkout"}},
		{Summary: cluster.ServiceSummary{Namespace: "pay", Name: "checkout"}},
	}}
	otel := &cluster.OTelSnapshot{APMTopology: &apm.Topology{
		Nodes:      []apm.TopologyNode{{Id: "shop/gateway", Name: "gateway", Namespace: "shop", Type: "service"}},
		CallerSide: true,
		CallerEdges: []apm.CallerEdge{
			{Namespace: "shop", Service: "gateway", PeerHost: "checkout.shop.svc.cluster.local", Calls: 50, Errors: 50},
			{Namespace: "shop", Service: "gateway", PeerHost: "api.example.com", Calls: 5},
		},
	}}
	graph := BuildFromSnapshot("test", snap, otel, nil)
	var calls []string
	for _, edge := range graph.Edges {
		if edge.Type == "calls" {
			calls = append(calls, edge.From+" -> "+edge.To)
		}
	}
	want := aiops.EntityKey("shop", "service", "gateway") + " -> " + aiops.EntityKey("shop", "service", "checkout")
	if len(calls) != 1 || calls[0] != want {
		t.Fatalf("calls 边 = %v, want [%s]", calls, want)
	}
}
