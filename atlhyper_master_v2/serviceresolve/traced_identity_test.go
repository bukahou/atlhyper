package serviceresolve

import (
	"reflect"
	"strings"
	"testing"
	"time"

	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/apm"

	"AtlHyper/model_v3/cluster"
)

// 链路名与路由后端（K8s Service 名）互查：服务页、SLO「看 <服务>」、延迟目标线都按它
func TestTracedNameAndBackendKeys(t *testing.T) {
	s := &cluster.ClusterSnapshot{
		Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "gateway"}}},
		ReplicaSets: []cluster.ReplicaSet{{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "gateway-1", OwnerKind: "Deployment", OwnerName: "gateway"}}},
		Pods:        []cluster.Pod{{Summary: cluster.PodSummary{Namespace: "shop", Name: "gateway-1-a", OwnerKind: "ReplicaSet", OwnerName: "gateway-1"}, Labels: map[string]string{"app": "gateway"}}},
		Services: []cluster.Service{
			{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "gateway"}, Selector: map[string]string{"app": "gateway"}},
			{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "gateway-headless"}, Selector: map[string]string{"app": "gateway"}},
			{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "other"}, Selector: map[string]string{"app": "other"}},
		},
		OTel: &cluster.OTelSnapshot{APMServices: []apm.APMService{{Name: "gateway-dev", Namespace: "shop", Workload: "gateway"}}},
	}
	if got := tracedNameOf(s, "shop", "gateway"); got != "gateway-dev" {
		t.Errorf("K8s Service 名 → 链路名：%q", got)
	}
	if got := tracedNameOf(s, "shop", "other"); got != "other" {
		t.Errorf("对不上时原样：%q", got)
	}
	if got := tracedNameOf(s, "shop", "gateway-dev"); got != "gateway-dev" {
		t.Errorf("本来就是链路名：%q", got)
	}
	for name, want := range map[string]struct {
		traced string
		ok     bool
	}{"gateway": {"gateway-dev", true}, "gateway-dev": {"gateway-dev", true}, "other": {"", false}} {
		if traced, ok := Of(s).TracedService("shop", name); traced != want.traced || ok != want.ok {
			t.Errorf("%s 有没有链路数据：%q %v，want %q %v", name, traced, ok, want.traced, want.ok)
		}
	}
	got := Of(s).BackendKeysOf("shop", "gateway-dev")
	if len(got) != 3 || got[0] != "shop/gateway" || got[1] != "shop/gateway-dev" || got[2] != "shop/gateway-headless" {
		t.Errorf("链路名的后端写法：自己 + 同一个服务的 K8s Service，排序：%v", got)
	}
}

// K8s Service → 链路名的批量对应（AIOps 引擎据此把 K8s Service 的实体并到链路名的实体上）：只列两者不同的；
// 同名的、认不出工作负载的、链路里没有认到同一个工作负载的名字的都不列
func TestTracedServiceNames(t *testing.T) {
	s := &cluster.ClusterSnapshot{
		Deployments: []cluster.Deployment{
			{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "gateway"}},
			{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "library"}},
		},
		ReplicaSets: []cluster.ReplicaSet{
			{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "gateway-1", OwnerKind: "Deployment", OwnerName: "gateway"}},
			{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "library-1", OwnerKind: "Deployment", OwnerName: "library"}},
		},
		Pods: []cluster.Pod{
			{Summary: cluster.PodSummary{Namespace: "shop", Name: "gateway-1-a", OwnerKind: "ReplicaSet", OwnerName: "gateway-1"}, Labels: map[string]string{"app": "gateway"}},
			{Summary: cluster.PodSummary{Namespace: "shop", Name: "library-1-a", OwnerKind: "ReplicaSet", OwnerName: "library-1"}, Labels: map[string]string{"app": "library"}},
		},
		Services: []cluster.Service{
			{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "gateway"}, Selector: map[string]string{"app": "gateway"}},
			{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "gateway-headless"}, Selector: map[string]string{"app": "gateway"}},
			{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "library"}, Selector: map[string]string{"app": "library"}},
			{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "redis"}, Selector: map[string]string{"app": "redis"}},
		},
		OTel: &cluster.OTelSnapshot{
			APMServices:      []apm.APMService{{Name: "library", Namespace: "shop", Workload: "library"}},
			ServiceWorkloads: []apm.ServiceWorkload{{Namespace: "shop", Service: "gateway-dev", Workload: "gateway"}},
		},
	}
	want := map[string]TracedIdentity{"shop/gateway": {Namespace: "shop", Name: "gateway-dev"}, "shop/gateway-headless": {Namespace: "shop", Name: "gateway-dev"}}
	if got := Of(s).TracedServiceNames(); !reflect.DeepEqual(got, want) {
		t.Errorf("对应 = %v, want %v", got, want)
	}
	for k8s, traced := range want {
		_, name, _ := strings.Cut(k8s, "/")
		if got := tracedNameOf(s, "shop", name); got != traced.Name {
			t.Errorf("TracedService(%s) = %q，与批量对应不一致", name, got)
		}
	}

	// 名字都相同（prod 的情形）：一个都不列
	s.OTel.ServiceWorkloads = []apm.ServiceWorkload{{Namespace: "shop", Service: "gateway", Workload: "gateway"}}
	s.Services = s.Services[:1]
	if got := Of(s).TracedServiceNames(); len(got) != 0 {
		t.Errorf("同名时不列：%v", got)
	}
	if got := Of((&cluster.ClusterSnapshot{Services: s.Services})).TracedServiceNames(); len(got) != 0 {
		t.Errorf("没有 OTel 时不列：%v", got)
	}
}

// 一个工作负载有几个链路名（改过名）：最近 7 天见过的优先，旧名字不会一直占着；都见过时按字母序（稳定，不来回换）
func TestTracedName_PrefersRecentlySeen(t *testing.T) {
	now := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	s := &cluster.ClusterSnapshot{
		FetchedAt:   now,
		Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "gateway"}}},
		ReplicaSets: []cluster.ReplicaSet{{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "gateway-1", OwnerKind: "Deployment", OwnerName: "gateway"}}},
		Pods:        []cluster.Pod{{Summary: cluster.PodSummary{Namespace: "shop", Name: "gateway-1-a", OwnerKind: "ReplicaSet", OwnerName: "gateway-1"}, Labels: map[string]string{"app": "gateway"}}},
		Services:    []cluster.Service{{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "gateway"}, Selector: map[string]string{"app": "gateway"}}},
		OTel: &cluster.OTelSnapshot{ServiceWorkloads: []apm.ServiceWorkload{
			{Namespace: "shop", Service: "a-old", Workload: "gateway", LastSeen: now.Add(-10 * 24 * time.Hour)},
			{Namespace: "shop", Service: "z-new", Workload: "gateway", LastSeen: now.Add(-time.Hour)},
		}},
	}
	if got := tracedNameOf(s, "shop", "gateway"); got != "z-new" {
		t.Errorf("改名前的旧名字超过 7 天没见过，取新名字：%q", got)
	}
	if got := Of(s).TracedServiceNames()["shop/gateway"].Name; got != "z-new" {
		t.Errorf("批量对应同样：%q", got)
	}
	s.OTel.ServiceWorkloads[0].LastSeen = now.Add(-2 * 24 * time.Hour)
	if got := tracedNameOf(s, "shop", "gateway"); got != "a-old" {
		t.Errorf("都在 7 天里见过时按字母序：%q", got)
	}
	// 最近的服务列表里的名字算刚见过
	s.OTel.ServiceWorkloads[0].LastSeen = now.Add(-10 * 24 * time.Hour)
	s.OTel.ServiceWorkloads[1].LastSeen = now.Add(-9 * 24 * time.Hour)
	s.OTel.APMServices = []apm.APMService{{Namespace: "shop", Name: "z-new", Workload: "gateway"}}
	if got := tracedNameOf(s, "shop", "gateway"); got != "z-new" {
		t.Errorf("在最近的服务列表里的优先：%q", got)
	}
}

// 工作负载 → 链路里的服务（对应规则的反向）：认到这个工作负载的链路服务都列出来，排好序；认不出时为空。
// 服务的命名空间与 K8s 命名空间相同时，名字与以前按名字认的一样（阳性对照）
func TestTracedIdentitiesOf(t *testing.T) {
	s := &cluster.ClusterSnapshot{
		Deployments:  []cluster.Deployment{{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "gateway"}}, {Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "web"}}},
		StatefulSets: []cluster.StatefulSet{{Summary: cluster.StatefulSetSummary{Namespace: "shop", Name: "db"}}},
		OTel: &cluster.OTelSnapshot{
			APMServices:      []apm.APMService{{Name: "gateway-dev", Namespace: "shop", Workload: "gateway"}, {Name: "web", Namespace: "shop"}},
			ServiceWorkloads: []apm.ServiceWorkload{{Namespace: "shop", Service: "gateway-old", Workload: "gateway"}},
		},
	}
	names := func(ids []TracedIdentity) []string {
		var out []string
		for _, id := range ids {
			out = append(out, id.Namespace+"/"+id.Name+"@"+id.Env)
		}
		return out
	}
	if got := names(Of(s).TracedIdentitiesOf("shop", "Deployment", "gateway")); len(got) != 2 || got[0] != "shop/gateway-dev@" || got[1] != "shop/gateway-old@" {
		t.Errorf("gateway 的链路服务：%v", got)
	}
	if got := names(Of(s).TracedIdentitiesOf("shop", "Deployment", "web")); len(got) != 1 || got[0] != "shop/web@" {
		t.Errorf("同名的链路服务：%v", got)
	}
	if got := Of(s).TracedIdentitiesOf("shop", "StatefulSet", "db"); len(got) != 0 {
		t.Errorf("链路里没有的：%v", got)
	}
}

// 服务的命名空间（shop）与 K8s 命名空间（shop-dev、shop-prod）不同：按 K8s 落点认出（命名空间，服务名，环境）；
// 同一个服务几个环境落在同一个工作负载上时环境为空
func TestTracedIdentitiesOf_ServiceNamespaceDiffers(t *testing.T) {
	s := &cluster.ClusterSnapshot{
		Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{Namespace: "shop-dev", Name: "checkout"}}, {Summary: cluster.DeploymentSummary{Namespace: "shop-prod", Name: "checkout"}}},
		OTel: &cluster.OTelSnapshot{APMServices: []apm.APMService{
			{Name: "checkout", Namespace: "shop", Environment: "dev", K8sNamespace: "shop-dev", WorkloadKind: "Deployment", WorkloadName: "checkout"},
			{Name: "checkout", Namespace: "shop", Environment: "prod", K8sNamespace: "shop-prod", WorkloadKind: "Deployment", WorkloadName: "checkout"},
		}},
	}
	if got := Of(s).TracedIdentitiesOf("shop-prod", "Deployment", "checkout"); len(got) != 1 || got[0] != (TracedIdentity{"shop", "checkout", "prod"}) {
		t.Errorf("shop-prod 里的 checkout：%+v", got)
	}
	if got := Of(s).TracedIdentitiesOf("shop", "Deployment", "checkout"); len(got) != 0 {
		t.Errorf("服务的命名空间里没有这个工作负载：%+v", got)
	}
	s.OTel.APMServices[1].K8sNamespace = "shop-dev"
	if got := Of(s).TracedIdentitiesOf("shop-dev", "Deployment", "checkout"); len(got) != 1 || got[0] != (TracedIdentity{"shop", "checkout", ""}) {
		t.Errorf("两个环境落在同一个工作负载上：%+v", got)
	}
}

// tracedNameOf 链路里的名字（认不出时原样），测试里比对名字用
func tracedNameOf(s *cluster.ClusterSnapshot, namespace, name string) string {
	if traced, ok := Of(s).TracedService(namespace, name); ok {
		return traced
	}
	return name
}
