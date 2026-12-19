package correlator

import (
	"testing"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/serviceresolve"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// targetsSnap K8s 命名空间 shop 里一个工作负载 gateway（一个 Pod，K8s Service gateway 选中它）；链路里主名 shop/gateway@dev 与 rows
func targetsSnap(rows ...apm.APMService) *cluster.ClusterSnapshot {
	main := apm.APMService{Namespace: "shop", Name: "gateway", Environment: "dev", K8sNamespace: "shop", WorkloadKind: "Deployment", WorkloadName: "gateway", SpanCount: 100}
	return &cluster.ClusterSnapshot{
		Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "gateway", Replicas: 1}}},
		ReplicaSets: []cluster.ReplicaSet{{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "gateway-7d", OwnerKind: "Deployment", OwnerName: "gateway"}}},
		Pods:        []cluster.Pod{{Summary: cluster.PodSummary{Namespace: "shop", Name: "gateway-7d-a", OwnerKind: "ReplicaSet", OwnerName: "gateway-7d"}, Labels: map[string]string{"app": "gateway"}}},
		Services:    []cluster.Service{{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "gateway"}, Selector: map[string]string{"app": "gateway"}}},
		OTel:        &cluster.OTelSnapshot{APMServices: append([]apm.APMService{main}, rows...)},
	}
}

// 「服务键 → 评分目标」只在服务命名空间、环境、K8s 命名空间、工作负载都相同且目标唯一时换；其余保持各自的实体
func TestBuildWithTargets_OnlyUniqueOwnerIsRouted(t *testing.T) {
	const main = "shop/service/gateway@dev"
	old := apm.APMService{Namespace: "shop", Name: "gateway-old", Environment: "dev", K8sNamespace: "shop", WorkloadKind: "Deployment", WorkloadName: "gateway", SpanCount: 100}
	cases := []struct {
		name   string
		edit   func(snap *cluster.ClusterSnapshot, row *apm.APMService)
		routed bool
	}{
		{"同一个工作负载的另一个名字", func(*cluster.ClusterSnapshot, *apm.APMService) {}, true},
		{"服务命名空间不同", func(_ *cluster.ClusterSnapshot, r *apm.APMService) { r.Namespace = "other" }, false},
		{"环境不同", func(_ *cluster.ClusterSnapshot, r *apm.APMService) { r.Environment = "prod" }, false},
		{"标的是另一个工作负载", func(s *cluster.ClusterSnapshot, r *apm.APMService) {
			r.WorkloadName = "checkout"
			s.Deployments = append(s.Deployments, cluster.Deployment{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "checkout"}})
		}, false},
		{"落在别的 K8s 命名空间", func(_ *cluster.ClusterSnapshot, r *apm.APMService) { r.K8sNamespace = "ops" }, false},
		{"认不出落点", func(_ *cluster.ClusterSnapshot, r *apm.APMService) {
			r.K8sNamespace, r.WorkloadKind, r.WorkloadName = "", "", ""
		}, false},
		{"两个 K8s Service 并到不同的实体（认不准）", func(s *cluster.ClusterSnapshot, _ *apm.APMService) {
			s.Services = append(s.Services, cluster.Service{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "edge"}, Selector: map[string]string{"app": "gateway"}})
			s.OTel.APMServices = append(s.OTel.APMServices, apm.APMService{Namespace: "shop", Name: "edge", Environment: "dev", K8sNamespace: "shop", WorkloadKind: "Deployment", WorkloadName: "gateway"})
		}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			row := old
			snap := targetsSnap()
			c.edit(snap, &row)
			snap.OTel.APMServices = append(snap.OTel.APMServices, row)
			key := aiops.ServiceKey(row.Namespace, row.Name, row.Environment)
			g, targets := BuildWithTargets("c1", snap, snap.OTel, aiops.ServiceEntityNames(serviceresolve.Of(snap).TracedServiceNames()), nil)
			if got := targets.TargetOf(key) == main; got != c.routed {
				t.Fatalf("%s 换到主名 = %v，want %v（%v）", key, got, c.routed, targets)
			}
			if c.routed == (g.Nodes[key] != nil) {
				t.Errorf("换了的不在图上、没换的各成实体：%s 在图上 = %v", key, g.Nodes[key] != nil)
			}
			if g.Nodes[main] == nil {
				t.Error("主名的实体在")
			}
		})
	}
}

// 已在图上的服务（K8s Service 并过来的、同名的）不换；keepOwn 说它自己的键上还有事件的这一轮也不换
func TestBuildWithTargets_OwnNodeAndHeldKeysStay(t *testing.T) {
	old := apm.APMService{Namespace: "shop", Name: "gateway-old", Environment: "dev", K8sNamespace: "shop", WorkloadKind: "Deployment", WorkloadName: "gateway"}
	snap := targetsSnap(old)
	const oldKey = "shop/service/gateway-old@dev"
	g, targets := BuildWithTargets("c1", snap, snap.OTel, nil, func(key string) bool { return key == oldKey })
	if len(targets) != 0 || g.Nodes[oldKey] == nil {
		t.Errorf("自己的键上还有事件：不换、各成实体；%v", targets)
	}
	_, targets = BuildWithTargets("c1", snap, snap.OTel, nil, nil)
	if _, routed := targets["shop/service/gateway@dev"]; routed {
		t.Error("主名自己在图上，不换")
	}
}

// 调用边两端用同一个对应：旧名字的边换到主名上；两个名字互相调用成了自环的不加，换完重复的只留一条
func TestBuildWithTargets_CallsUseTargets(t *testing.T) {
	old := apm.APMService{Namespace: "shop", Name: "gateway-old", Environment: "dev", K8sNamespace: "shop", WorkloadKind: "Deployment", WorkloadName: "gateway"}
	snap := targetsSnap(old)
	snap.OTel.APMTopology = &apm.Topology{
		Nodes: []apm.TopologyNode{
			{Id: "shop/client@dev", Name: "client", Namespace: "shop", Environment: "dev", Type: "service"},
			{Id: "shop/gateway@dev", Name: "gateway", Namespace: "shop", Environment: "dev", Type: "service"},
			{Id: "shop/gateway-old@dev", Name: "gateway-old", Namespace: "shop", Environment: "dev", Type: "service"},
		},
		Edges: []apm.TopologyEdge{
			{Source: "shop/client@dev", Target: "shop/gateway@dev", CallCount: 10},
			{Source: "shop/client@dev", Target: "shop/gateway-old@dev", CallCount: 10},
			{Source: "shop/gateway-old@dev", Target: "shop/gateway@dev", CallCount: 10},
		},
	}
	g, _ := BuildWithTargets("c1", snap, snap.OTel, nil, nil)
	got := callEdges(g)
	if len(got) != 1 || got[0] != "shop/service/client@dev -> shop/service/gateway@dev" {
		t.Errorf("calls = %v, want 只有 client → gateway 一条", got)
	}
	if g.Nodes["shop/service/gateway-old@dev"] != nil {
		t.Error("旧名字不在图上")
	}
}
