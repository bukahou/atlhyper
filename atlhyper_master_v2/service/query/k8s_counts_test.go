package query

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master_v2/model/convert"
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
	got := resourceCounts(snap, time.Now())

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
	if g := got.Sections[2].Kinds[1]; g.Kind != "gateway" || g.Group != "network" || g.Count != 1 || g.Abnormal == nil || *g.Abnormal != 1 || g.Collection.State != cluster.CollectionCollected {
		t.Errorf("Gateway：%+v", g)
	}
	if r := got.Sections[2].Kinds[2]; r.Kind != "httproute" || r.Group != "network" || r.Count != 3 || r.Abnormal != nil {
		t.Errorf("HTTPRoute：%+v", r)
	}
	snap.Gateways, snap.GatewaysNotCollected = nil, true
	if g := resourceCounts(snap, time.Now()).Sections[2].Kinds[1]; g.Collection.State != cluster.CollectionNotCollected || g.Collection.Reason == nil || *g.Collection.Reason != cluster.CollectionReasonNoPermission {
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
	for _, s := range resourceCounts(snap, time.Now()).Sections {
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

// 每类个数带这一类的采集情况（与列表同一个函数）：没采到的类个数为 0 不代表没有；别的类照常是采到
func TestResourceCounts_Collection(t *testing.T) {
	fetched := time.Now()
	snap := &cluster.ClusterSnapshot{FetchedAt: fetched, HPAs: []cluster.HorizontalPodAutoscaler{}, Services: make([]cluster.Service, 2),
		StaleKinds: []cluster.StaleKind{{Kind: cluster.StaleKindDeployments, Unavailable: true}, {Kind: cluster.StaleKindServices, LastSuccessAt: fetched.Add(-time.Minute)}}}
	got := map[string]string{}
	for _, s := range resourceCounts(snap, fetched).Sections {
		for _, k := range s.Kinds {
			got[k.Kind] = k.Collection.State
		}
	}
	if len(got) != 21 {
		t.Fatalf("%d 类", len(got))
	}
	for kind, want := range got {
		switch kind {
		case "deployment":
			if want != cluster.CollectionNotCollected {
				t.Errorf("deployment：%s", want)
			}
		case "service":
			if want != cluster.CollectionReused {
				t.Errorf("service：%s", want)
			}
		default:
			if want != cluster.CollectionCollected {
				t.Errorf("%s：%s，别的类没采到不影响它", kind, want)
			}
		}
	}
}

// 页签合计照算（没采到的按 0、沿用的按上次的数），另给这个页签里不是这一轮采到的那几类（按左侧顺序），页面据它标「数不全」
func TestResourceCounts_GroupIncomplete(t *testing.T) {
	fetched := time.Now()
	last := fetched.Add(-time.Minute)
	snap := &cluster.ClusterSnapshot{FetchedAt: fetched, HPAs: []cluster.HorizontalPodAutoscaler{},
		Deployments: make([]cluster.Deployment, 3), Jobs: make([]cluster.Job, 2), Services: make([]cluster.Service, 4), Pods: make([]cluster.Pod, 5),
		StaleKinds: []cluster.StaleKind{
			{Kind: cluster.StaleKindJobs, LastSuccessAt: last, Unavailable: true},
			{Kind: cluster.StaleKindDeployments, LastSuccessAt: last},
		}}
	groups := map[string]model.ResourceGroupCount{}
	for _, g := range resourceCounts(snap, fetched).Groups {
		groups[g.Key] = g
	}
	w := groups["workloads"]
	if w.Count != 5 {
		t.Errorf("工作负载合计照算（3 个沿用的 Deployment + 2 个 Job）：%d", w.Count)
	}
	if len(w.Incomplete) != 2 || w.Incomplete[0].Kind != "deployment" || w.Incomplete[0].Collection.State != cluster.CollectionReused ||
		w.Incomplete[1].Kind != "job" || w.Incomplete[1].Collection.State != cluster.CollectionNotCollected {
		t.Errorf("工作负载里不是这一轮采到的：%+v", w.Incomplete)
	}
	if w.Incomplete[1].Collection.LastSuccessAt == nil {
		t.Errorf("带最后一次采到的时刻：%+v", w.Incomplete[1].Collection)
	}
	// 阳性对照：别的页签都是这一轮采到的 → 空数组（不是 null），合计不变
	for _, key := range []string{"pods", "network", "storage", "config", "events"} {
		if g := groups[key]; g.Incomplete == nil || len(g.Incomplete) != 0 {
			t.Errorf("%s：%+v", key, g.Incomplete)
		}
	}
	if groups["pods"].Count != 5 || groups["network"].Count != 4 {
		t.Errorf("pods %d，network %d", groups["pods"].Count, groups["network"].Count)
	}
}

// Agent 太久没上报：每个页签的每一类都算沿用，原因是 Agent 太久没上报
func TestResourceCounts_GroupIncomplete_AgentSilent(t *testing.T) {
	fetched := time.Now().Add(-10 * time.Minute)
	snap := &cluster.ClusterSnapshot{FetchedAt: fetched, HPAs: []cluster.HorizontalPodAutoscaler{}}
	for _, g := range resourceCounts(snap, time.Now()).Groups {
		if len(g.Incomplete) == 0 {
			t.Errorf("%s：没标", g.Key)
		}
		for _, k := range g.Incomplete {
			if k.Collection.State != cluster.CollectionReused || k.Collection.Reason == nil || *k.Collection.Reason != cluster.CollectionReasonAgentSilent {
				t.Errorf("%s/%s：%+v", g.Key, k.Kind, k.Collection)
			}
		}
	}
}

// 资源页的 21 类都认得出采集器类别（认不出时只会一直算「采到」）
func TestResourceLayout_StaleKinds(t *testing.T) {
	n := 0
	for _, sec := range resourceLayout {
		for _, k := range sec.kinds {
			n++
			if convert.StaleKindOf(k.kind) == "" {
				t.Errorf("%s 没有采集器类别", k.kind)
			}
		}
	}
	if n != 21 {
		t.Errorf("%d 类", n)
	}
}
