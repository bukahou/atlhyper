package serviceresolve

import (
	"testing"

	"AtlHyper/model_v3/apm"

	"AtlHyper/model_v3/cluster"
)

// splitPlacementSnap 服务命名空间 shop 里的两个服务 checkout、gateway，各落在不同的 K8s 命名空间（team-a / team-b），
// 两边的工作负载都叫 api；sameNs 为真时两个都落在 team-a（同一个工作负载）
func splitPlacementSnap(sameNs bool) *cluster.ClusterSnapshot {
	gatewayNs := "team-b"
	if sameNs {
		gatewayNs = "team-a"
	}
	return &cluster.ClusterSnapshot{
		Deployments: []cluster.Deployment{
			{Summary: cluster.DeploymentSummary{Name: "api", Namespace: "team-a"}},
			{Summary: cluster.DeploymentSummary{Name: "api", Namespace: "team-b"}},
		},
		OTel: &cluster.OTelSnapshot{APMServices: []apm.APMService{
			{Namespace: "shop", Name: "checkout", K8sNamespace: "team-a", WorkloadKind: "Deployment", WorkloadName: "api"},
			{Namespace: "shop", Name: "gateway", K8sNamespace: gatewayNs, WorkloadKind: "Deployment", WorkloadName: "api"},
		}},
	}
}

// 同一个服务命名空间里两个服务落在不同的 K8s 命名空间、工作负载同名：完整的对象身份带落点，两个不同；
// 对照：落在同一个 K8s 命名空间时是同一个
func TestResolveService_ObjectKeyCarriesPlacement(t *testing.T) {
	if same := splitPlacementSnap(true); Of(same).ResolveService("shop", "checkout").ObjectKey() != Of(same).ResolveService("shop", "gateway").ObjectKey() {
		t.Error("对照：落在同一个 K8s 命名空间的同一个工作负载，对象身份相同")
	}
	s := splitPlacementSnap(false)
	if a, b := Of(s).ResolveService("shop", "checkout").ObjectKey(), Of(s).ResolveService("shop", "gateway").ObjectKey(); a != "team-a/Deployment/api" || b != "team-b/Deployment/api" {
		t.Errorf("完整的对象身份带落点：%q %q", a, b)
	}
	if k := (ServiceTarget{}).ObjectKey(); k != "" {
		t.Errorf("认不出工作负载时为空：%q", k)
	}
}
