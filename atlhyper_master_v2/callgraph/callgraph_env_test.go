package callgraph

import (
	"testing"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// 新版 Agent：调用方带环境与 K8s 命名空间。短主机名在调用方的 K8s 命名空间里认，被调方按 K8s 落点反查服务身份；
// 边两端的 Id 带环境，与被调方记的那条对上；ClusterIP 认得出
func TestBuild_CallerEnvAndK8sNamespace(t *testing.T) {
	snap := &cluster.ClusterSnapshot{
		Services: []cluster.Service{
			{Summary: cluster.ServiceSummary{Namespace: "shop-dev", Name: "checkout", ClusterIP: "10.96.0.10"}},
			{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "checkout"}},
		},
		OTel: &cluster.OTelSnapshot{APMServices: []apm.APMService{
			{Namespace: "shop", Name: "gateway", Environment: "dev", K8sNamespace: "shop-dev"},
			{Namespace: "shop", Name: "checkout", Environment: "dev", K8sNamespace: "shop-dev"},
		}},
	}
	topo := &apm.Topology{
		Nodes: []apm.TopologyNode{
			{Id: "shop/gateway@dev", Name: "gateway", Namespace: "shop", Environment: "dev", Type: "service"},
			{Id: "shop/checkout@dev", Name: "checkout", Namespace: "shop", Environment: "dev", Type: "service"},
		},
		Edges: []apm.TopologyEdge{{Source: "shop/gateway@dev", Target: "shop/checkout@dev", CallCount: 9}},
		CallerEdges: []apm.CallerEdge{
			{Namespace: "shop", Service: "gateway", Environment: "dev", K8sNamespace: "shop-dev", PeerHost: "checkout", Calls: 6},
			{Namespace: "shop", Service: "gateway", Environment: "dev", K8sNamespace: "shop-dev", PeerHost: "10.96.0.10:8080", Calls: 4},
		},
		CallerSide: true, CallerK8s: true,
	}
	g := Build(snap, topo)
	e := edgeOf(t, g, "shop/gateway@dev", "shop/checkout@dev")
	if e.Calls != 10 || e.SourceEnv != "dev" || e.TargetEnv != "dev" || e.Callee == nil || e.Callee.Calls != 9 {
		t.Errorf("短主机名与 ClusterIP 合成一条、与被调方记的对上：%+v", e)
	}
	if len(g.Unresolved) != 0 {
		t.Errorf("都认得出：%+v", g.Unresolved)
	}
}

// 旧版 Agent（没带调用方的 K8s 命名空间）：短主机名按调用方的服务命名空间认，与以前一样
func TestBuild_OldAgentShortHostInServiceNamespace(t *testing.T) {
	g := Build(snapshotWith(), topoWith(true, []apm.CallerEdge{{Namespace: "shop", Service: "gateway", PeerHost: "checkout", Calls: 3}}))
	if e := edgeOf(t, g, "shop/gateway", "shop/checkout"); e.Calls != 3 {
		t.Errorf("%+v", e)
	}
}
