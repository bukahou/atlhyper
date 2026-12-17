package cluster

import (
	"reflect"
	"strings"
	"testing"
	"time"

	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/apm"
)

func TestPodsOwnedBy(t *testing.T) {
	s := &ClusterSnapshot{
		ReplicaSets: []ReplicaSet{
			{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "web-1", OwnerKind: "Deployment", OwnerName: "web"}},
			{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "other-1", OwnerKind: "Deployment", OwnerName: "other"}},
		},
		Pods: []Pod{
			{Summary: PodSummary{Namespace: "shop", Name: "web-1-a", OwnerKind: "ReplicaSet", OwnerName: "web-1"}},
			{Summary: PodSummary{Namespace: "shop", Name: "other-1-a", OwnerKind: "ReplicaSet", OwnerName: "other-1"}},
			{Summary: PodSummary{Namespace: "elsewhere", Name: "web-1-b", OwnerKind: "ReplicaSet", OwnerName: "web-1"}},
			{Summary: PodSummary{Namespace: "data", Name: "db-0", OwnerKind: "StatefulSet", OwnerName: "db"}},
		},
	}
	pods, rs := s.PodsOwnedBy("shop", "Deployment", "web")
	if len(pods) != 1 || pods[0].Summary.Name != "web-1-a" || len(rs) != 1 || rs[0] != "web-1" {
		t.Errorf("Deployment 经 ReplicaSet 找，别的命名空间的不算：%v %v", pods, rs)
	}
	pods, rs = s.PodsOwnedBy("data", "StatefulSet", "db")
	if len(pods) != 1 || pods[0].Summary.Name != "db-0" || len(rs) != 0 {
		t.Errorf("StatefulSet 直接看所有者：%v %v", pods, rs)
	}
}

func TestPodsSelectedBy(t *testing.T) {
	s := &ClusterSnapshot{Pods: []Pod{
		{Summary: PodSummary{Namespace: "shop", Name: "web-a"}, Labels: map[string]string{"app": "web", "tier": "fe"}},
		{Summary: PodSummary{Namespace: "shop", Name: "api-a"}, Labels: map[string]string{"app": "api"}},
		{Summary: PodSummary{Namespace: "other", Name: "web-b"}, Labels: map[string]string{"app": "web"}},
	}}
	pods := s.PodsSelectedBy("shop", map[string]string{"app": "web"})
	if len(pods) != 1 || pods[0].Summary.Name != "web-a" {
		t.Errorf("同命名空间、标签都对上的才算：%v", pods)
	}
	if got := s.PodsSelectedBy("shop", nil); got != nil {
		t.Errorf("选择器为空时一个都不选（K8s 的约定：没有选择器的 Service 不指向 Pod）：%v", got)
	}
}

// 没有 EndpointSlice 信息时按选择器从 Pod 推出后端：已结束的 Pod 不算；就绪看 Ready 条件；已有后端信息的照用
func TestSelectedBackends(t *testing.T) {
	ready := []PodCondition{{Type: "Ready", Status: "True"}}
	snap := &ClusterSnapshot{Pods: []Pod{
		{Summary: PodSummary{Name: "a", Namespace: "shop", NodeName: "n1"}, Labels: map[string]string{"app": "api"}, Status: PodStatus{Phase: "Running", PodIP: "10.0.0.1", Conditions: ready}},
		{Summary: PodSummary{Name: "b", Namespace: "shop"}, Labels: map[string]string{"app": "api"}, Status: PodStatus{Phase: "Running", PodIP: "10.0.0.2"}},
		{Summary: PodSummary{Name: "c", Namespace: "shop"}, Labels: map[string]string{"app": "api"}, Status: PodStatus{Phase: "Succeeded"}},
		{Summary: PodSummary{Name: "d", Namespace: "other"}, Labels: map[string]string{"app": "api"}, Status: PodStatus{Phase: "Running", Conditions: ready}},
	}}
	svc := &Service{Summary: ServiceSummary{Name: "api", Namespace: "shop"}, Selector: map[string]string{"app": "api"}}
	b := snap.SelectedBackends(svc)
	if b == nil || b.Summary.Total != 2 || b.Summary.Ready != 1 || b.Summary.NotReady != 1 || len(b.Endpoints) != 2 || b.Endpoints[0].TargetRef.Name != "a" || b.Endpoints[0].Address != "10.0.0.1" {
		t.Errorf("%+v", b)
	}
	if snap.SelectedBackends(&Service{Summary: ServiceSummary{Namespace: "shop"}}) != nil {
		t.Error("没有选择器不推")
	}
	given := &ServiceBackends{Summary: BackendSummary{Ready: 9, Total: 9}}
	if got := snap.SelectedBackends(&Service{Selector: map[string]string{"app": "api"}, Backends: given}); got != given {
		t.Error("已有 EndpointSlice 信息时照用")
	}
}

// 链路服务的 Pod：链路里标了 Deployment 的按它找（服务名与 K8s 对象名不同也对得上）；没标时退回同名 Service 的选择器，再退回同名的工作负载
func TestServicePods(t *testing.T) {
	s := &ClusterSnapshot{
		ReplicaSets: []ReplicaSet{
			{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "gateway-1", OwnerKind: "Deployment", OwnerName: "gateway"}},
			{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "batch-1", OwnerKind: "Deployment", OwnerName: "batch"}},
		},
		Pods: []Pod{
			{Summary: PodSummary{Namespace: "shop", Name: "gateway-1-a", OwnerKind: "ReplicaSet", OwnerName: "gateway-1"}, Labels: map[string]string{"app": "gateway"}},
			{Summary: PodSummary{Namespace: "shop", Name: "web-a", OwnerKind: "ReplicaSet", OwnerName: "x"}, Labels: map[string]string{"app": "web"}},
			{Summary: PodSummary{Namespace: "shop", Name: "batch-1-a", OwnerKind: "ReplicaSet", OwnerName: "batch-1"}},
		},
		Services: []Service{{Summary: ServiceSummary{Namespace: "shop", Name: "web"}, Selector: map[string]string{"app": "web"}}},
		OTel:     &OTelSnapshot{APMServices: []apm.APMService{{Name: "gateway-dev", Namespace: "shop", Workload: "gateway"}}},
	}
	if pods := s.ServicePods("shop", "gateway-dev"); len(pods) != 1 || pods[0].Summary.Name != "gateway-1-a" {
		t.Errorf("链路里标了 Deployment：%v", pods)
	}
	if pods := s.ServicePods("shop", "web"); len(pods) != 1 || pods[0].Summary.Name != "web-a" {
		t.Errorf("退回同名 Service 的选择器：%v", pods)
	}
	if pods := s.ServicePods("shop", "batch"); len(pods) != 1 || pods[0].Summary.Name != "batch-1-a" {
		t.Errorf("再退回同名的工作负载：%v", pods)
	}
	if pods := s.ServicePods("shop", "none"); pods != nil {
		t.Errorf("对不上时为 nil（不知道）：%v", pods)
	}
}

// 对应规则同时认出工作负载：链路标的 Deployment、Service 选中的 Pod 同属的工作负载、同名工作负载；
// 工作负载在而 Pod 都没了（副本为 0）时仍给出工作负载
func TestResolveService(t *testing.T) {
	s := &ClusterSnapshot{
		Deployments: []Deployment{
			{Summary: DeploymentSummary{Namespace: "shop", Name: "gateway"}},
			{Summary: DeploymentSummary{Namespace: "shop", Name: "idle"}},
		},
		StatefulSets: []StatefulSet{{Summary: StatefulSetSummary{Namespace: "shop", Name: "db"}}},
		ReplicaSets: []ReplicaSet{
			{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "gateway-1", OwnerKind: "Deployment", OwnerName: "gateway"}},
			{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "idle-1", OwnerKind: "Deployment", OwnerName: "idle"}},
		},
		Pods: []Pod{
			{Summary: PodSummary{Namespace: "shop", Name: "gateway-1-a", OwnerKind: "ReplicaSet", OwnerName: "gateway-1"}, Labels: map[string]string{"app": "gateway"}},
			{Summary: PodSummary{Namespace: "shop", Name: "db-0", OwnerKind: "StatefulSet", OwnerName: "db"}, Labels: map[string]string{"app": "db", "tier": "data"}},
			{Summary: PodSummary{Namespace: "shop", Name: "cache-0", OwnerKind: "StatefulSet", OwnerName: "cache"}, Labels: map[string]string{"tier": "data"}},
		},
		Services: []Service{
			{Summary: ServiceSummary{Namespace: "shop", Name: "gateway"}, Selector: map[string]string{"app": "gateway"}},
			{Summary: ServiceSummary{Namespace: "shop", Name: "database"}, Selector: map[string]string{"app": "db"}},
			{Summary: ServiceSummary{Namespace: "shop", Name: "data"}, Selector: map[string]string{"tier": "data"}},
		},
		OTel: &OTelSnapshot{APMServices: []apm.APMService{
			{Name: "gateway-dev", Namespace: "shop", Workload: "gateway"},
			{Name: "idle-dev", Namespace: "shop", Workload: "idle"},
		}},
	}
	cases := []struct {
		name, kind, workload string
		pods                 int
	}{
		{"gateway-dev", "Deployment", "gateway", 1}, // 链路里标的 Deployment
		{"gateway", "Deployment", "gateway", 1},     // 同名 Service 选中的 Pod 同属一个工作负载
		{"database", "StatefulSet", "db", 1},        // Service 名与工作负载名不同
		{"data", "", "", 2},                         // 选中的 Pod 不属于同一个工作负载：只有 Pod
		{"idle-dev", "Deployment", "idle", 0},       // 副本为 0：工作负载在、没有 Pod
		{"idle", "Deployment", "idle", 0},           // 同名工作负载、副本为 0
		{"none", "", "", 0},
	}
	for _, c := range cases {
		got := s.ResolveService("shop", c.name)
		if got.Kind != c.kind || got.Workload != c.workload || len(got.Pods) != c.pods {
			t.Errorf("%s：%s/%s，%d 个 Pod", c.name, got.Kind, got.Workload, len(got.Pods))
		}
		if c.pods == 0 && got.Pods != nil {
			t.Errorf("%s：没有 Pod 时为 nil（与 ServicePods 一致）", c.name)
		}
	}
	if !s.SameService("shop", "gateway-dev", "gateway") || s.SameService("shop", "gateway-dev", "database") || s.SameService("shop", "data", "none") {
		t.Error("同一个服务 = 名字相同，或认到同一个工作负载")
	}
}

// 链路名与路由后端（K8s Service 名）互查：服务页、SLO「看 <服务>」、延迟目标线都按它
func TestTracedNameAndBackendKeys(t *testing.T) {
	s := &ClusterSnapshot{
		Deployments: []Deployment{{Summary: DeploymentSummary{Namespace: "shop", Name: "gateway"}}},
		ReplicaSets: []ReplicaSet{{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "gateway-1", OwnerKind: "Deployment", OwnerName: "gateway"}}},
		Pods:        []Pod{{Summary: PodSummary{Namespace: "shop", Name: "gateway-1-a", OwnerKind: "ReplicaSet", OwnerName: "gateway-1"}, Labels: map[string]string{"app": "gateway"}}},
		Services: []Service{
			{Summary: ServiceSummary{Namespace: "shop", Name: "gateway"}, Selector: map[string]string{"app": "gateway"}},
			{Summary: ServiceSummary{Namespace: "shop", Name: "gateway-headless"}, Selector: map[string]string{"app": "gateway"}},
			{Summary: ServiceSummary{Namespace: "shop", Name: "other"}, Selector: map[string]string{"app": "other"}},
		},
		OTel: &OTelSnapshot{APMServices: []apm.APMService{{Name: "gateway-dev", Namespace: "shop", Workload: "gateway"}}},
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
		if traced, ok := s.TracedService("shop", name); traced != want.traced || ok != want.ok {
			t.Errorf("%s 有没有链路数据：%q %v，want %q %v", name, traced, ok, want.traced, want.ok)
		}
	}
	got := s.BackendKeysOf("shop", "gateway-dev")
	if len(got) != 3 || got[0] != "shop/gateway" || got[1] != "shop/gateway-dev" || got[2] != "shop/gateway-headless" {
		t.Errorf("链路名的后端写法：自己 + 同一个服务的 K8s Service，排序：%v", got)
	}
}

// 服务闲了、不在最近 15 分钟的服务列表里：按 Agent 记下的最近 7 天的对应照样认出工作负载与 Pod
func TestResolveService_RemembersIdleTracedService(t *testing.T) {
	s := &ClusterSnapshot{
		Deployments: []Deployment{{Summary: DeploymentSummary{Namespace: "shop", Name: "gateway"}}},
		ReplicaSets: []ReplicaSet{{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "gateway-1", OwnerKind: "Deployment", OwnerName: "gateway"}}},
		Pods:        []Pod{{Summary: PodSummary{Namespace: "shop", Name: "gateway-1-a", OwnerKind: "ReplicaSet", OwnerName: "gateway-1"}}},
		OTel:        &OTelSnapshot{ServiceWorkloads: []apm.ServiceWorkload{{Namespace: "shop", Service: "gateway-dev", Workload: "gateway"}}},
	}
	if got := s.ResolveService("shop", "gateway-dev"); got.Workload != "gateway" || len(got.Pods) != 1 {
		t.Errorf("按记下的对应认：%+v", got)
	}
	if got := tracedNameOf(s, "shop", "gateway"); got != "gateway-dev" {
		t.Errorf("K8s 名 → 链路名同样认得出：%q", got)
	}
	// 最近 15 分钟的服务列表里标的与记下的不同时（刚改过 Deployment）以最近的为准
	s.OTel.APMServices = []apm.APMService{{Name: "gateway-dev", Namespace: "shop", Workload: "gateway-v2"}}
	s.Deployments = append(s.Deployments, Deployment{Summary: DeploymentSummary{Namespace: "shop", Name: "gateway-v2"}})
	if got := s.ResolveService("shop", "gateway-dev"); got.Workload != "gateway-v2" {
		t.Errorf("最近的服务列表优先：%+v", got)
	}
}

// K8s Service → 链路名的批量对应（AIOps 引擎据此把 K8s Service 的实体并到链路名的实体上）：只列两者不同的；
// 同名的、认不出工作负载的、链路里没有认到同一个工作负载的名字的都不列
func TestTracedServiceNames(t *testing.T) {
	s := &ClusterSnapshot{
		Deployments: []Deployment{
			{Summary: DeploymentSummary{Namespace: "shop", Name: "gateway"}},
			{Summary: DeploymentSummary{Namespace: "shop", Name: "library"}},
		},
		ReplicaSets: []ReplicaSet{
			{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "gateway-1", OwnerKind: "Deployment", OwnerName: "gateway"}},
			{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "library-1", OwnerKind: "Deployment", OwnerName: "library"}},
		},
		Pods: []Pod{
			{Summary: PodSummary{Namespace: "shop", Name: "gateway-1-a", OwnerKind: "ReplicaSet", OwnerName: "gateway-1"}, Labels: map[string]string{"app": "gateway"}},
			{Summary: PodSummary{Namespace: "shop", Name: "library-1-a", OwnerKind: "ReplicaSet", OwnerName: "library-1"}, Labels: map[string]string{"app": "library"}},
		},
		Services: []Service{
			{Summary: ServiceSummary{Namespace: "shop", Name: "gateway"}, Selector: map[string]string{"app": "gateway"}},
			{Summary: ServiceSummary{Namespace: "shop", Name: "gateway-headless"}, Selector: map[string]string{"app": "gateway"}},
			{Summary: ServiceSummary{Namespace: "shop", Name: "library"}, Selector: map[string]string{"app": "library"}},
			{Summary: ServiceSummary{Namespace: "shop", Name: "redis"}, Selector: map[string]string{"app": "redis"}},
		},
		OTel: &OTelSnapshot{
			APMServices:      []apm.APMService{{Name: "library", Namespace: "shop", Workload: "library"}},
			ServiceWorkloads: []apm.ServiceWorkload{{Namespace: "shop", Service: "gateway-dev", Workload: "gateway"}},
		},
	}
	want := map[string]TracedIdentity{"shop/gateway": {Namespace: "shop", Name: "gateway-dev"}, "shop/gateway-headless": {Namespace: "shop", Name: "gateway-dev"}}
	if got := s.TracedServiceNames(); !reflect.DeepEqual(got, want) {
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
	if got := s.TracedServiceNames(); len(got) != 0 {
		t.Errorf("同名时不列：%v", got)
	}
	if got := (&ClusterSnapshot{Services: s.Services}).TracedServiceNames(); len(got) != 0 {
		t.Errorf("没有 OTel 时不列：%v", got)
	}
}

// 一个工作负载有几个链路名（改过名）：最近 7 天见过的优先，旧名字不会一直占着；都见过时按字母序（稳定，不来回换）
func TestTracedName_PrefersRecentlySeen(t *testing.T) {
	now := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	s := &ClusterSnapshot{
		FetchedAt:   now,
		Deployments: []Deployment{{Summary: DeploymentSummary{Namespace: "shop", Name: "gateway"}}},
		ReplicaSets: []ReplicaSet{{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "gateway-1", OwnerKind: "Deployment", OwnerName: "gateway"}}},
		Pods:        []Pod{{Summary: PodSummary{Namespace: "shop", Name: "gateway-1-a", OwnerKind: "ReplicaSet", OwnerName: "gateway-1"}, Labels: map[string]string{"app": "gateway"}}},
		Services:    []Service{{Summary: ServiceSummary{Namespace: "shop", Name: "gateway"}, Selector: map[string]string{"app": "gateway"}}},
		OTel: &OTelSnapshot{ServiceWorkloads: []apm.ServiceWorkload{
			{Namespace: "shop", Service: "a-old", Workload: "gateway", LastSeen: now.Add(-10 * 24 * time.Hour)},
			{Namespace: "shop", Service: "z-new", Workload: "gateway", LastSeen: now.Add(-time.Hour)},
		}},
	}
	if got := tracedNameOf(s, "shop", "gateway"); got != "z-new" {
		t.Errorf("改名前的旧名字超过 7 天没见过，取新名字：%q", got)
	}
	if got := s.TracedServiceNames()["shop/gateway"].Name; got != "z-new" {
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
	s := &ClusterSnapshot{
		Deployments:  []Deployment{{Summary: DeploymentSummary{Namespace: "shop", Name: "gateway"}}, {Summary: DeploymentSummary{Namespace: "shop", Name: "web"}}},
		StatefulSets: []StatefulSet{{Summary: StatefulSetSummary{Namespace: "shop", Name: "db"}}},
		OTel: &OTelSnapshot{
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
	if got := names(s.TracedIdentitiesOf("shop", "Deployment", "gateway")); len(got) != 2 || got[0] != "shop/gateway-dev@" || got[1] != "shop/gateway-old@" {
		t.Errorf("gateway 的链路服务：%v", got)
	}
	if got := names(s.TracedIdentitiesOf("shop", "Deployment", "web")); len(got) != 1 || got[0] != "shop/web@" {
		t.Errorf("同名的链路服务：%v", got)
	}
	if got := s.TracedIdentitiesOf("shop", "StatefulSet", "db"); len(got) != 0 {
		t.Errorf("链路里没有的：%v", got)
	}
}

// 服务的命名空间（shop）与 K8s 命名空间（shop-dev、shop-prod）不同：按 K8s 落点认出（命名空间，服务名，环境）；
// 同一个服务几个环境落在同一个工作负载上时环境为空
func TestTracedIdentitiesOf_ServiceNamespaceDiffers(t *testing.T) {
	s := &ClusterSnapshot{
		Deployments: []Deployment{{Summary: DeploymentSummary{Namespace: "shop-dev", Name: "checkout"}}, {Summary: DeploymentSummary{Namespace: "shop-prod", Name: "checkout"}}},
		OTel: &OTelSnapshot{APMServices: []apm.APMService{
			{Name: "checkout", Namespace: "shop", Environment: "dev", K8sNamespace: "shop-dev", WorkloadKind: "Deployment", WorkloadName: "checkout"},
			{Name: "checkout", Namespace: "shop", Environment: "prod", K8sNamespace: "shop-prod", WorkloadKind: "Deployment", WorkloadName: "checkout"},
		}},
	}
	if got := s.TracedIdentitiesOf("shop-prod", "Deployment", "checkout"); len(got) != 1 || got[0] != (TracedIdentity{"shop", "checkout", "prod"}) {
		t.Errorf("shop-prod 里的 checkout：%+v", got)
	}
	if got := s.TracedIdentitiesOf("shop", "Deployment", "checkout"); len(got) != 0 {
		t.Errorf("服务的命名空间里没有这个工作负载：%+v", got)
	}
	s.OTel.APMServices[1].K8sNamespace = "shop-dev"
	if got := s.TracedIdentitiesOf("shop-dev", "Deployment", "checkout"); len(got) != 1 || got[0] != (TracedIdentity{"shop", "checkout", ""}) {
		t.Errorf("两个环境落在同一个工作负载上：%+v", got)
	}
}

// tracedNameOf 链路里的名字（认不出时原样），测试里比对名字用
func tracedNameOf(s *ClusterSnapshot, namespace, name string) string {
	if traced, ok := s.TracedService(namespace, name); ok {
		return traced
	}
	return name
}
