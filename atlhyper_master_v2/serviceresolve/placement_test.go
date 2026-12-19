package serviceresolve

import (
	"testing"

	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/apm"

	"AtlHyper/model_v3/cluster"
)

// twoEnvSnapshot 同名服务 shop/checkout 在两个环境：dev 跑在 K8s 命名空间 shop-dev、prod 跑在 shop-prod，
// 各有一个同名 Deployment 与 K8s Service；服务这会儿闲着（不在服务清单里），只有记下的对应
func twoEnvSnapshot() *cluster.ClusterSnapshot {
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

// 表 14：同名服务两个环境闲着时，各对到自己 K8s 命名空间里的工作负载
func TestResolveServiceEnv_RecordedPlacementPerEnvironment(t *testing.T) {
	s := twoEnvSnapshot()
	for _, env := range []string{"dev", "prod"} {
		got := Of(s).ResolveServiceEnv("shop", "checkout", &env)
		if got.K8sNamespace != "shop-"+env || got.Workload != "checkout" || len(got.Pods) != 1 || got.Pods[0].Summary.Namespace != "shop-"+env {
			t.Errorf("%s：%+v", env, got)
		}
	}
}

// K8s Service 反查：K8s 命名空间与服务命名空间不同时按 K8s 落点认到（命名空间，服务名，环境）
func TestTracedIdentityOf_ByK8sPlacement(t *testing.T) {
	s := twoEnvSnapshot()
	for _, env := range []string{"dev", "prod"} {
		id, ok := Of(s).TracedIdentityOf("shop-"+env, "checkout")
		if !ok || id != (TracedIdentity{Namespace: "shop", Name: "checkout", Env: env}) {
			t.Errorf("shop-%s/checkout → %+v %v", env, id, ok)
		}
	}
	names := Of(s).TracedServiceNames()
	if names["shop-prod/checkout"] != (TracedIdentity{Namespace: "shop", Name: "checkout", Env: "prod"}) || len(names) != 2 {
		t.Errorf("批量对应：%+v", names)
	}
	if traced, ok := Of(s).TracedService("shop-dev", "checkout"); !ok || traced != "checkout" {
		t.Errorf("SLO「看 <服务>」：%q %v", traced, ok)
	}
	if keys := Of(s).BackendKeysOf("shop", "checkout"); len(keys) != 1 || keys[0] != "shop-dev/checkout" && keys[0] != "shop-prod/checkout" {
		t.Logf("不分环境时落点认不准，按服务命名空间：%v", keys)
	}
}

// 两种命名空间相同（今天的情形）：与以前按名字认的一样（阳性对照）；都认不出时 ok = false
func TestTracedIdentityOf_SameNamespaceUnchanged(t *testing.T) {
	s := twoEnvSnapshot()
	s.OTel.ServiceWorkloads = []apm.ServiceWorkload{{Namespace: "shop-dev", Service: "checkout-api", Workload: "checkout"}}
	if id, ok := Of(s).TracedIdentityOf("shop-dev", "checkout"); !ok || id != (TracedIdentity{Namespace: "shop-dev", Name: "checkout-api"}) {
		t.Errorf("同一个命名空间：%+v %v", id, ok)
	}
	if _, ok := Of(s).TracedIdentityOf("shop-prod", "checkout"); ok {
		t.Error("别的 K8s 命名空间里认不出")
	}
	if got := Of(s).TracedServiceNames(); len(got) != 1 || got["shop-dev/checkout"].Name != "checkout-api" {
		t.Errorf("批量对应：%+v", got)
	}
}

// 路由后端反查：同一 K8s 命名空间里另一个 K8s Service 的名字按对应规则落到别的 K8s 命名空间里同名的工作负载时，
// 不是同一个服务（按完整的对象身份比，不只比类型 / 名字）；落在同一个 K8s 命名空间、选中同一个工作负载的照旧算（阳性对照）
func TestBackendKeysOf_SameWorkloadNameInOtherK8sNamespace(t *testing.T) {
	s := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{APMServices: []apm.APMService{
		{Namespace: "shop", Name: "gateway", K8sNamespace: "shop", WorkloadKind: "Deployment", WorkloadName: "web"},
		{Namespace: "shop", Name: "frontend", K8sNamespace: "shop-other", WorkloadKind: "Deployment", WorkloadName: "web"},
	}}}
	for _, ns := range []string{"shop", "shop-other"} {
		s.Deployments = append(s.Deployments, cluster.Deployment{Summary: cluster.DeploymentSummary{Namespace: ns, Name: "web"}})
		s.ReplicaSets = append(s.ReplicaSets, cluster.ReplicaSet{CommonMeta: model_v3.CommonMeta{Namespace: ns, Name: "web-1", OwnerKind: "Deployment", OwnerName: "web"}})
		s.Pods = append(s.Pods, cluster.Pod{Summary: cluster.PodSummary{Namespace: ns, Name: "web-1-a", OwnerKind: "ReplicaSet", OwnerName: "web-1"}, Labels: map[string]string{"app": "web"}})
	}
	s.Services = []cluster.Service{
		{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "frontend"}, Selector: map[string]string{"app": "other"}},
		{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "web-headless"}, Selector: map[string]string{"app": "web"}},
	}
	got := Of(s).BackendKeysOf("shop", "gateway")
	if len(got) != 2 || got[0] != "shop/gateway" || got[1] != "shop/web-headless" {
		t.Errorf("只认落在同一个 K8s 命名空间、同一个工作负载的 K8s Service：%v", got)
	}
}
