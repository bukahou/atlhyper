package query

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// 源头事件标到哪个服务上：源头服务与这一行的服务落在不同 K8s 命名空间、工作负载同名时不标（按完整的对象身份比）；
// 对照：落在同一个 K8s 命名空间的同一个工作负载照旧标上
func TestIncidentRoots_ComparesFullObject(t *testing.T) {
	snap := func(gatewayNs string) *cluster.ClusterSnapshot {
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
	roots := rootsOf([]*aiops.Incident{{ID: "inc-1", Subject: "shop/service/gateway", RootCause: "shop/service/gateway"}})
	if id := roots.idOf(snap("team-b"), "shop", "checkout", nil); id != "" {
		t.Errorf("落在 team-b 的同名工作负载不是 checkout：%q", id)
	}
	if id := roots.idOf(snap("team-a"), "shop", "checkout", nil); id != "inc-1" {
		t.Errorf("对照：同一个工作负载照旧标上：%q", id)
	}
	// 源头是工作负载（K8s 命名空间 shop 的 api）：服务 checkout 落在 team-a 的 api，不标
	s := snap("team-b")
	s.Deployments = append(s.Deployments, cluster.Deployment{Summary: cluster.DeploymentSummary{Name: "api", Namespace: "shop"}})
	wl := rootsOf([]*aiops.Incident{{ID: "inc-2", Subject: "shop/deployment/api", RootCause: "shop/pod/api-1"}})
	if id := wl.idOf(s, "shop", "checkout", nil); id != "" {
		t.Errorf("源头在 shop 的 api、服务落在 team-a 的 api：%q", id)
	}
}
