package serviceresolve

import (
	"testing"

	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/apm"

	"AtlHyper/model_v3/cluster"
)

func TestPodsOwnedBy(t *testing.T) {
	s := &cluster.ClusterSnapshot{
		ReplicaSets: []cluster.ReplicaSet{
			{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "web-1", OwnerKind: "Deployment", OwnerName: "web"}},
			{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "other-1", OwnerKind: "Deployment", OwnerName: "other"}},
		},
		Pods: []cluster.Pod{
			{Summary: cluster.PodSummary{Namespace: "shop", Name: "web-1-a", OwnerKind: "ReplicaSet", OwnerName: "web-1"}},
			{Summary: cluster.PodSummary{Namespace: "shop", Name: "other-1-a", OwnerKind: "ReplicaSet", OwnerName: "other-1"}},
			{Summary: cluster.PodSummary{Namespace: "elsewhere", Name: "web-1-b", OwnerKind: "ReplicaSet", OwnerName: "web-1"}},
			{Summary: cluster.PodSummary{Namespace: "data", Name: "db-0", OwnerKind: "StatefulSet", OwnerName: "db"}},
		},
	}
	pods, rs := Of(s).PodsOwnedBy("shop", "Deployment", "web")
	if len(pods) != 1 || pods[0].Summary.Name != "web-1-a" || len(rs) != 1 || rs[0] != "web-1" {
		t.Errorf("Deployment 经 ReplicaSet 找，别的命名空间的不算：%v %v", pods, rs)
	}
	pods, rs = Of(s).PodsOwnedBy("data", "StatefulSet", "db")
	if len(pods) != 1 || pods[0].Summary.Name != "db-0" || len(rs) != 0 {
		t.Errorf("StatefulSet 直接看所有者：%v %v", pods, rs)
	}
}

func TestPodsSelectedBy(t *testing.T) {
	s := &cluster.ClusterSnapshot{Pods: []cluster.Pod{
		{Summary: cluster.PodSummary{Namespace: "shop", Name: "web-a"}, Labels: map[string]string{"app": "web", "tier": "fe"}},
		{Summary: cluster.PodSummary{Namespace: "shop", Name: "api-a"}, Labels: map[string]string{"app": "api"}},
		{Summary: cluster.PodSummary{Namespace: "other", Name: "web-b"}, Labels: map[string]string{"app": "web"}},
	}}
	pods := Of(s).PodsSelectedBy("shop", map[string]string{"app": "web"})
	if len(pods) != 1 || pods[0].Summary.Name != "web-a" {
		t.Errorf("同命名空间、标签都对上的才算：%v", pods)
	}
	if got := Of(s).PodsSelectedBy("shop", nil); got != nil {
		t.Errorf("选择器为空时一个都不选（K8s 的约定：没有选择器的 Service 不指向 Pod）：%v", got)
	}
}

// 没有 EndpointSlice 信息时按选择器从 Pod 推出后端：已结束的 Pod 不算；就绪看 Ready 条件；已有后端信息的照用
func TestSelectedBackends(t *testing.T) {
	ready := []cluster.PodCondition{{Type: "Ready", Status: "True"}}
	snap := &cluster.ClusterSnapshot{Pods: []cluster.Pod{
		{Summary: cluster.PodSummary{Name: "a", Namespace: "shop", NodeName: "n1"}, Labels: map[string]string{"app": "api"}, Status: cluster.PodStatus{Phase: "Running", PodIP: "10.0.0.1", Conditions: ready}},
		{Summary: cluster.PodSummary{Name: "b", Namespace: "shop"}, Labels: map[string]string{"app": "api"}, Status: cluster.PodStatus{Phase: "Running", PodIP: "10.0.0.2"}},
		{Summary: cluster.PodSummary{Name: "c", Namespace: "shop"}, Labels: map[string]string{"app": "api"}, Status: cluster.PodStatus{Phase: "Succeeded"}},
		{Summary: cluster.PodSummary{Name: "d", Namespace: "other"}, Labels: map[string]string{"app": "api"}, Status: cluster.PodStatus{Phase: "Running", Conditions: ready}},
	}}
	svc := &cluster.Service{Summary: cluster.ServiceSummary{Name: "api", Namespace: "shop"}, Selector: map[string]string{"app": "api"}}
	b := Of(snap).SelectedBackends(svc)
	if b == nil || b.Summary.Total != 2 || b.Summary.Ready != 1 || b.Summary.NotReady != 1 || len(b.Endpoints) != 2 || b.Endpoints[0].TargetRef.Name != "a" || b.Endpoints[0].Address != "10.0.0.1" {
		t.Errorf("%+v", b)
	}
	if Of(snap).SelectedBackends(&cluster.Service{Summary: cluster.ServiceSummary{Namespace: "shop"}}) != nil {
		t.Error("没有选择器不推")
	}
	given := &cluster.ServiceBackends{Summary: cluster.BackendSummary{Ready: 9, Total: 9}}
	if got := Of(snap).SelectedBackends(&cluster.Service{Selector: map[string]string{"app": "api"}, Backends: given}); got != given {
		t.Error("已有 EndpointSlice 信息时照用")
	}
}

// 链路服务的 Pod：链路里标了 Deployment 的按它找（服务名与 K8s 对象名不同也对得上）；没标时退回同名 Service 的选择器，再退回同名的工作负载
func TestServicePods(t *testing.T) {
	s := &cluster.ClusterSnapshot{
		ReplicaSets: []cluster.ReplicaSet{
			{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "gateway-1", OwnerKind: "Deployment", OwnerName: "gateway"}},
			{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "batch-1", OwnerKind: "Deployment", OwnerName: "batch"}},
		},
		Pods: []cluster.Pod{
			{Summary: cluster.PodSummary{Namespace: "shop", Name: "gateway-1-a", OwnerKind: "ReplicaSet", OwnerName: "gateway-1"}, Labels: map[string]string{"app": "gateway"}},
			{Summary: cluster.PodSummary{Namespace: "shop", Name: "web-a", OwnerKind: "ReplicaSet", OwnerName: "x"}, Labels: map[string]string{"app": "web"}},
			{Summary: cluster.PodSummary{Namespace: "shop", Name: "batch-1-a", OwnerKind: "ReplicaSet", OwnerName: "batch-1"}},
		},
		Services: []cluster.Service{{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "web"}, Selector: map[string]string{"app": "web"}}},
		OTel:     &cluster.OTelSnapshot{APMServices: []apm.APMService{{Name: "gateway-dev", Namespace: "shop", Workload: "gateway"}}},
	}
	if pods := Of(s).ServicePods("shop", "gateway-dev"); len(pods) != 1 || pods[0].Summary.Name != "gateway-1-a" {
		t.Errorf("链路里标了 Deployment：%v", pods)
	}
	if pods := Of(s).ServicePods("shop", "web"); len(pods) != 1 || pods[0].Summary.Name != "web-a" {
		t.Errorf("退回同名 Service 的选择器：%v", pods)
	}
	if pods := Of(s).ServicePods("shop", "batch"); len(pods) != 1 || pods[0].Summary.Name != "batch-1-a" {
		t.Errorf("再退回同名的工作负载：%v", pods)
	}
	if pods := Of(s).ServicePods("shop", "none"); pods != nil {
		t.Errorf("对不上时为 nil（不知道）：%v", pods)
	}
}
