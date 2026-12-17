package tools

import (
	"testing"

	"AtlHyper/atlhyper_master_v2/aiops"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// placedSnapshot 服务 shop/checkout 两个环境：dev 跑在 K8s 命名空间 shop-dev、prod 跑在 shop-prod（服务的命名空间与 K8s 命名空间不同）
func placedSnapshot() *cluster.ClusterSnapshot {
	s := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{ServiceWorkloads: []apm.ServiceWorkload{
		{Namespace: "shop", Service: "checkout", Environment: "dev", K8sNamespace: "shop-dev", Workload: "checkout"},
		{Namespace: "shop", Service: "checkout", Environment: "prod", K8sNamespace: "shop-prod", Workload: "checkout"},
	}}}
	for _, ns := range []string{"shop-dev", "shop-prod"} {
		s.Deployments = append(s.Deployments, cluster.Deployment{Summary: cluster.DeploymentSummary{Namespace: ns, Name: "checkout"}})
		s.ReplicaSets = append(s.ReplicaSets, cluster.ReplicaSet{CommonMeta: model_v3.CommonMeta{Namespace: ns, Name: "checkout-1", OwnerKind: "Deployment", OwnerName: "checkout"}})
		s.Pods = append(s.Pods, cluster.Pod{Summary: cluster.PodSummary{Namespace: ns, Name: "checkout-1-a", OwnerKind: "ReplicaSet", OwnerName: "checkout-1"}, Labels: map[string]string{"app": "checkout"}})
		s.Services = append(s.Services, cluster.Service{Summary: cluster.ServiceSummary{Namespace: ns, Name: "checkout"}, Selector: map[string]string{"app": "checkout"}})
	}
	return s
}

// 模型给 K8s Service 的命名空间与名字：认到链路里的服务身份（命名空间、环境都按 K8s 落点），实体键与引擎的一致；
// 给链路里的命名空间与环境时直接是它
func TestServiceEntityKey_ByK8sPlacement(t *testing.T) {
	s := placedSnapshot()
	if got, want := serviceEntityKey(s, "shop-dev", "checkout", ""), aiops.ServiceKey("shop", "checkout", "dev"); got != want {
		t.Errorf("K8s 命名空间 shop-dev：%s，期望 %s", got, want)
	}
	if got, want := serviceEntityKey(s, "shop", "checkout", "prod"), aiops.ServiceKey("shop", "checkout", "prod"); got != want {
		t.Errorf("链路里的命名空间 + 环境：%s，期望 %s", got, want)
	}
	b := backendOf(s, "shop-prod/checkout")
	if b.TracedName != "checkout" || b.TracedNamespace != "shop" || b.TracedEnvironment != "prod" {
		t.Errorf("入口转给的 K8s Service 在链路里是谁：%+v", b)
	}
}

// 两种命名空间相同（今天的情形）：与以前一样（阳性对照）
func TestServiceEntityKey_SameNamespaceUnchanged(t *testing.T) {
	s := placedSnapshot()
	s.OTel.ServiceWorkloads = nil
	s.OTel.APMServices = []apm.APMService{{Name: "checkout", Namespace: "shop-dev", Environment: "dev"}}
	if got, want := serviceEntityKey(s, "shop-dev", "checkout", ""), aiops.ServiceKey("shop-dev", "checkout", "dev"); got != want {
		t.Errorf("同一个命名空间、一个环境：%s，期望 %s", got, want)
	}
	s.OTel.APMServices = []apm.APMService{{Name: "checkout", Namespace: "shop-dev"}}
	if got, want := serviceEntityKey(s, "shop-dev", "checkout", ""), aiops.ServiceKey("shop-dev", "checkout", ""); got != want {
		t.Errorf("没报环境：%s，期望 %s", got, want)
	}
	if b := backendOf(s, "shop-dev/checkout"); b.TracedName != "checkout" || b.TracedNamespace != "shop-dev" || b.TracedEnvironment != "" {
		t.Errorf("入口：%+v", b)
	}
	if got := serviceEntityKey(s, "shop-dev", "nope", ""); got != aiops.ServiceKey("shop-dev", "nope", "") {
		t.Errorf("对不上链路里的服务：原样：%s", got)
	}
}
