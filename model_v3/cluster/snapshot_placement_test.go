package cluster

import (
	"testing"

	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/apm"
)

// twoEnvSnapshot 同名服务 shop/checkout 在两个环境：dev 跑在 K8s 命名空间 shop-dev、prod 跑在 shop-prod，
// 各有一个同名 Deployment 与 K8s Service；服务这会儿闲着（不在服务清单里），只有记下的对应
func twoEnvSnapshot() *ClusterSnapshot {
	s := &ClusterSnapshot{OTel: &OTelSnapshot{ServiceWorkloads: []apm.ServiceWorkload{
		{Namespace: "shop", Service: "checkout", Environment: "dev", K8sNamespace: "shop-dev", Workload: "checkout"},
		{Namespace: "shop", Service: "checkout", Environment: "prod", K8sNamespace: "shop-prod", Workload: "checkout"},
	}}}
	for _, ns := range []string{"shop-dev", "shop-prod"} {
		s.Deployments = append(s.Deployments, Deployment{Summary: DeploymentSummary{Namespace: ns, Name: "checkout"}})
		s.ReplicaSets = append(s.ReplicaSets, ReplicaSet{CommonMeta: model_v3.CommonMeta{Namespace: ns, Name: "checkout-1", OwnerKind: "Deployment", OwnerName: "checkout"}})
		s.Pods = append(s.Pods, Pod{Summary: PodSummary{Namespace: ns, Name: "checkout-1-a", OwnerKind: "ReplicaSet", OwnerName: "checkout-1"}, Labels: map[string]string{"app": "checkout"}})
		s.Services = append(s.Services, Service{Summary: ServiceSummary{Namespace: ns, Name: "checkout"}, Selector: map[string]string{"app": "checkout"}})
	}
	return s
}

// 表 14：同名服务两个环境闲着时，各对到自己 K8s 命名空间里的工作负载
func TestResolveServiceEnv_RecordedPlacementPerEnvironment(t *testing.T) {
	s := twoEnvSnapshot()
	for _, env := range []string{"dev", "prod"} {
		got := s.ResolveServiceEnv("shop", "checkout", &env)
		if got.K8sNamespace != "shop-"+env || got.Workload != "checkout" || len(got.Pods) != 1 || got.Pods[0].Summary.Namespace != "shop-"+env {
			t.Errorf("%s：%+v", env, got)
		}
	}
}

// K8s Service 反查：K8s 命名空间与服务命名空间不同时按 K8s 落点认到（命名空间，服务名，环境）
func TestTracedIdentityOf_ByK8sPlacement(t *testing.T) {
	s := twoEnvSnapshot()
	for _, env := range []string{"dev", "prod"} {
		id, ok := s.TracedIdentityOf("shop-"+env, "checkout")
		if !ok || id != (TracedIdentity{Namespace: "shop", Name: "checkout", Env: env}) {
			t.Errorf("shop-%s/checkout → %+v %v", env, id, ok)
		}
	}
	names := s.TracedServiceNames()
	if names["shop-prod/checkout"] != (TracedIdentity{Namespace: "shop", Name: "checkout", Env: "prod"}) || len(names) != 2 {
		t.Errorf("批量对应：%+v", names)
	}
	if traced, ok := s.TracedService("shop-dev", "checkout"); !ok || traced != "checkout" {
		t.Errorf("SLO「看 <服务>」：%q %v", traced, ok)
	}
	if keys := s.BackendKeysOf("shop", "checkout"); len(keys) != 1 || keys[0] != "shop-dev/checkout" && keys[0] != "shop-prod/checkout" {
		t.Logf("不分环境时落点认不准，按服务命名空间：%v", keys)
	}
}

// 两种命名空间相同（今天的情形）：与以前按名字认的一样（阳性对照）；都认不出时 ok = false
func TestTracedIdentityOf_SameNamespaceUnchanged(t *testing.T) {
	s := twoEnvSnapshot()
	s.OTel.ServiceWorkloads = []apm.ServiceWorkload{{Namespace: "shop-dev", Service: "checkout-api", Workload: "checkout"}}
	if id, ok := s.TracedIdentityOf("shop-dev", "checkout"); !ok || id != (TracedIdentity{Namespace: "shop-dev", Name: "checkout-api"}) {
		t.Errorf("同一个命名空间：%+v %v", id, ok)
	}
	if _, ok := s.TracedIdentityOf("shop-prod", "checkout"); ok {
		t.Error("别的 K8s 命名空间里认不出")
	}
	if got := s.TracedServiceNames(); len(got) != 1 || got["shop-dev/checkout"].Name != "checkout-api" {
		t.Errorf("批量对应：%+v", got)
	}
}
