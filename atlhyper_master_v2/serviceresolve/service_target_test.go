package serviceresolve

import (
	"testing"

	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/apm"

	"AtlHyper/model_v3/cluster"
)

// 对应规则同时认出工作负载：链路标的 Deployment、Service 选中的 Pod 同属的工作负载、同名工作负载；
// 工作负载在而 Pod 都没了（副本为 0）时仍给出工作负载
func TestResolveService(t *testing.T) {
	s := &cluster.ClusterSnapshot{
		Deployments: []cluster.Deployment{
			{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "gateway"}},
			{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "idle"}},
		},
		StatefulSets: []cluster.StatefulSet{{Summary: cluster.StatefulSetSummary{Namespace: "shop", Name: "db"}}},
		ReplicaSets: []cluster.ReplicaSet{
			{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "gateway-1", OwnerKind: "Deployment", OwnerName: "gateway"}},
			{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "idle-1", OwnerKind: "Deployment", OwnerName: "idle"}},
		},
		Pods: []cluster.Pod{
			{Summary: cluster.PodSummary{Namespace: "shop", Name: "gateway-1-a", OwnerKind: "ReplicaSet", OwnerName: "gateway-1"}, Labels: map[string]string{"app": "gateway"}},
			{Summary: cluster.PodSummary{Namespace: "shop", Name: "db-0", OwnerKind: "StatefulSet", OwnerName: "db"}, Labels: map[string]string{"app": "db", "tier": "data"}},
			{Summary: cluster.PodSummary{Namespace: "shop", Name: "cache-0", OwnerKind: "StatefulSet", OwnerName: "cache"}, Labels: map[string]string{"tier": "data"}},
		},
		Services: []cluster.Service{
			{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "gateway"}, Selector: map[string]string{"app": "gateway"}},
			{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "database"}, Selector: map[string]string{"app": "db"}},
			{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "data"}, Selector: map[string]string{"tier": "data"}},
		},
		OTel: &cluster.OTelSnapshot{APMServices: []apm.APMService{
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
		got := Of(s).ResolveService("shop", c.name)
		if got.Kind != c.kind || got.Workload != c.workload || len(got.Pods) != c.pods {
			t.Errorf("%s：%s/%s，%d 个 Pod", c.name, got.Kind, got.Workload, len(got.Pods))
		}
		if c.pods == 0 && got.Pods != nil {
			t.Errorf("%s：没有 Pod 时为 nil（与 ServicePods 一致）", c.name)
		}
	}
}

// 服务闲了、不在最近 15 分钟的服务列表里：按 Agent 记下的最近 7 天的对应照样认出工作负载与 Pod
func TestResolveService_RemembersIdleTracedService(t *testing.T) {
	s := &cluster.ClusterSnapshot{
		Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "gateway"}}},
		ReplicaSets: []cluster.ReplicaSet{{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "gateway-1", OwnerKind: "Deployment", OwnerName: "gateway"}}},
		Pods:        []cluster.Pod{{Summary: cluster.PodSummary{Namespace: "shop", Name: "gateway-1-a", OwnerKind: "ReplicaSet", OwnerName: "gateway-1"}}},
		OTel:        &cluster.OTelSnapshot{ServiceWorkloads: []apm.ServiceWorkload{{Namespace: "shop", Service: "gateway-dev", Workload: "gateway"}}},
	}
	if got := Of(s).ResolveService("shop", "gateway-dev"); got.Workload != "gateway" || len(got.Pods) != 1 {
		t.Errorf("按记下的对应认：%+v", got)
	}
	if got := tracedNameOf(s, "shop", "gateway"); got != "gateway-dev" {
		t.Errorf("K8s 名 → 链路名同样认得出：%q", got)
	}
	// 最近 15 分钟的服务列表里标的与记下的不同时（刚改过 Deployment）以最近的为准
	s.OTel.APMServices = []apm.APMService{{Name: "gateway-dev", Namespace: "shop", Workload: "gateway-v2"}}
	s.Deployments = append(s.Deployments, cluster.Deployment{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "gateway-v2"}})
	if got := Of(s).ResolveService("shop", "gateway-dev"); got.Workload != "gateway-v2" {
		t.Errorf("最近的服务列表优先：%+v", got)
	}
}
