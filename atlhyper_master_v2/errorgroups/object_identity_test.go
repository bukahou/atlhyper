package errorgroups

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// splitPlacement 服务命名空间 shop 里 checkout、gateway 两个服务，各落在 team-a / gatewayNs 的同名工作负载 api 上
func splitPlacement(gatewayNs string) *cluster.ClusterSnapshot {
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

// 错误挂到哪起事件：两个服务落在不同 K8s 命名空间、工作负载同名时不是同一个（按完整的对象身份比）；
// 对照：落在同一个 K8s 命名空间的同一个工作负载照旧挂上；主体是工作负载时按它自己的 K8s 命名空间比
func TestIncidentFor_ComparesFullObject(t *testing.T) {
	inc := &aiops.Incident{ID: "inc-1", Subject: "shop/service/gateway", SubjectNamespace: "shop", SubjectName: "gateway"}
	if id := incidentFor(splitPlacement("team-b"), []*aiops.Incident{inc}, "shop", "checkout", ""); id != "" {
		t.Errorf("落在 team-b 的同名工作负载不是 checkout 的：%q", id)
	}
	if id := incidentFor(splitPlacement("team-a"), []*aiops.Incident{inc}, "shop", "checkout", ""); id != "inc-1" {
		t.Errorf("对照：同一个工作负载照旧挂上：%q", id)
	}
	// 主体是工作负载（K8s 命名空间 shop）：服务 checkout 落在 team-a 的 api，不是同一个
	wl := &aiops.Incident{ID: "inc-2", Subject: "shop/deployment/api", SubjectNamespace: "shop", SubjectName: "api"}
	s := splitPlacement("team-b")
	s.Deployments = append(s.Deployments, cluster.Deployment{Summary: cluster.DeploymentSummary{Name: "api", Namespace: "shop"}})
	if id := incidentFor(s, []*aiops.Incident{wl}, "shop", "checkout", ""); id != "" {
		t.Errorf("主体在 shop 的 api、服务落在 team-a 的 api：%q", id)
	}
}
