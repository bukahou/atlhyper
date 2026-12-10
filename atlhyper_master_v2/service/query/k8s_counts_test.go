package query

import (
	"testing"

	"AtlHyper/model_v3/cluster"
)

func TestResourceCounts_GroupsAndSections(t *testing.T) {
	no := false
	snap := &cluster.ClusterSnapshot{
		Deployments:     make([]cluster.Deployment, 3),
		StatefulSets:    make([]cluster.StatefulSet, 1),
		CronJobs:        make([]cluster.CronJob, 2),
		Pods:            make([]cluster.Pod, 9),
		Services:        make([]cluster.Service, 4),
		NetworkPolicies: make([]cluster.NetworkPolicy, 1),
		HPAs:            make([]cluster.HorizontalPodAutoscaler, 2),
		HTTPRoutes:      make([]cluster.HTTPRoute, 3),
		Gateways:        []cluster.Gateway{{Name: "edge", Ready: &no}},
		ConfigMaps:      make([]cluster.ConfigMap, 5),
		Namespaces:      make([]cluster.Namespace, 6),
		Events:          make([]cluster.Event, 7),
	}
	got := resourceCounts(snap)

	groups := map[string]int{}
	order := []string{}
	for _, g := range got.Groups {
		groups[g.Key] = g.Count
		order = append(order, g.Key)
	}
	want := map[string]int{"workloads": 8, "pods": 9, "network": 9, "storage": 0, "config": 11, "events": 7}
	for k, v := range want {
		if groups[k] != v {
			t.Errorf("页签 %s = %d，want %d", k, groups[k], v)
		}
	}
	if len(order) != 6 || order[0] != "workloads" || order[5] != "events" {
		t.Errorf("页签顺序 %v", order)
	}
	if got.Groups[0].First != "deployment" || got.Groups[4].First != "configmap" {
		t.Errorf("页签先打开的那一类 %+v", got.Groups)
	}

	kinds := 0
	for _, s := range got.Sections {
		kinds += len(s.Kinds)
	}
	if len(got.Sections) != 7 || kinds != 21 {
		t.Errorf("左侧 %d 个分类、%d 类", len(got.Sections), kinds)
	}
	// HPA 放在工作负载最后、HTTPRoute 放在网络里 Service 之后（这个集群的入口都走 Gateway API）
	if h := got.Sections[0].Kinds[5]; h.Kind != "hpa" || h.Group != "workloads" || h.Count != 2 || h.Abnormal != nil {
		t.Errorf("HPA：%+v", h)
	}
	// Gateway 在 Service 之后、HTTPRoute 之前（路由挂在 Gateway 上）；状态不正常的算进「不正常的」
	if g := got.Sections[2].Kinds[1]; g.Kind != "gateway" || g.Group != "network" || g.Count != 1 || g.Abnormal == nil || *g.Abnormal != 1 || g.NotCollected {
		t.Errorf("Gateway：%+v", g)
	}
	if r := got.Sections[2].Kinds[2]; r.Kind != "httproute" || r.Group != "network" || r.Count != 3 || r.Abnormal != nil {
		t.Errorf("HTTPRoute：%+v", r)
	}
	snap.Gateways, snap.GatewaysNotCollected = nil, true
	if g := resourceCounts(snap).Sections[2].Kinds[1]; !g.NotCollected {
		t.Errorf("Agent 没有读权限：标没采到 %+v", g)
	}
	if ns := got.Sections[5].Kinds[2]; ns.Kind != "namespace" || ns.Group != "config" || ns.Count != 6 {
		t.Errorf("命名空间放在「策略与空间」、属于「配置」页签：%+v", ns)
	}
}

// 每类「不正常的」个数：有状态规则的类给数，没有正常与否之分的类为 null（前端据此决定能不能筛）
func TestResourceCounts_Abnormal(t *testing.T) {
	snap := &cluster.ClusterSnapshot{
		Pods: []cluster.Pod{
			{Status: cluster.PodStatus{Phase: "Failed"}},
			{Status: cluster.PodStatus{Phase: "Running", Conditions: []cluster.PodCondition{{Type: "Ready", Status: "True"}}}},
		},
		PersistentVolumeClaims: []cluster.PersistentVolumeClaim{{Phase: "Pending"}, {Phase: "Bound"}},
		Services:               []cluster.Service{{Selector: map[string]string{"app": "a"}, Backends: &cluster.ServiceBackends{Summary: cluster.BackendSummary{Ready: 0, Total: 1}}}},
		Events:                 []cluster.Event{{Type: "Warning", Reason: "BackOff"}, {Type: "Normal", Reason: "Pulled"}},
		ConfigMaps:             make([]cluster.ConfigMap, 3),
	}
	got := map[string]*int{}
	for _, s := range resourceCounts(snap).Sections {
		for _, k := range s.Kinds {
			got[k.Kind] = k.Abnormal
		}
	}
	for kind, want := range map[string]int{"pod": 1, "persistentvolumeclaim": 1, "service": 1, "event": 1, "deployment": 0} {
		if got[kind] == nil || *got[kind] != want {
			t.Errorf("%s 不正常的个数 %v，want %d", kind, got[kind], want)
		}
	}
	for _, kind := range []string{"configmap", "secret", "networkpolicy", "serviceaccount", "limitrange", "namespace"} {
		if got[kind] != nil {
			t.Errorf("%s 没有正常与否之分，应为 null：%d", kind, *got[kind])
		}
	}
}
