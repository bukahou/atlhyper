package serviceresolve

import (
	"testing"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/kube"

	"AtlHyper/model_v3/cluster"
)

// K8s Service 反查链路服务按工作负载对上时比完整的对象身份（落点的 K8s 命名空间 / 类型 / 名字）：
// 两个 K8s 命名空间里各有一个同名 Deployment，各自的链路服务只对到自己 K8s 命名空间里的那个
func TestTracedIdentityOf_SameWorkloadNameInTwoK8sNamespaces(t *testing.T) {
	s := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{ServiceWorkloads: []apm.ServiceWorkload{
		{Namespace: "shop", Service: "storefront", K8sNamespace: "team-a", Workload: "web"},
		{Namespace: "shop", Service: "catalog", K8sNamespace: "team-b", Workload: "web"},
	}}}
	for _, ns := range []string{"team-a", "team-b"} {
		s.Deployments = append(s.Deployments, cluster.Deployment{Summary: cluster.DeploymentSummary{Namespace: ns, Name: "web"}})
		s.ReplicaSets = append(s.ReplicaSets, cluster.ReplicaSet{CommonMeta: kube.CommonMeta{Namespace: ns, Name: "web-1", OwnerKind: "Deployment", OwnerName: "web"}})
		s.Pods = append(s.Pods, cluster.Pod{Summary: cluster.PodSummary{Namespace: ns, Name: "web-1-a", OwnerKind: "ReplicaSet", OwnerName: "web-1"}, Labels: map[string]string{"app": "web"}})
		s.Services = append(s.Services, cluster.Service{Summary: cluster.ServiceSummary{Namespace: ns, Name: "frontend"}, Selector: map[string]string{"app": "web"}})
	}
	want := map[string]TracedIdentity{"team-a": {Namespace: "shop", Name: "storefront"}, "team-b": {Namespace: "shop", Name: "catalog"}}
	for ns, w := range want {
		if id, ok := Of(s).TracedIdentityOf(ns, "frontend"); !ok || id != w {
			t.Errorf("%s/frontend → %+v %v，应为 %+v", ns, id, ok, w)
		}
	}
	names := Of(s).TracedServiceNames()
	if names["team-a/frontend"] != want["team-a"] || names["team-b/frontend"] != want["team-b"] {
		t.Errorf("批量对应：%+v", names)
	}
}
