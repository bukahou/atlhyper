package query

import (
	"testing"

	"AtlHyper/model_v3/cluster"
)

func TestResourceCounts_GroupsAndSections(t *testing.T) {
	snap := &cluster.ClusterSnapshot{
		Deployments:     make([]cluster.Deployment, 3),
		StatefulSets:    make([]cluster.StatefulSet, 1),
		CronJobs:        make([]cluster.CronJob, 2),
		Pods:            make([]cluster.Pod, 9),
		Services:        make([]cluster.Service, 4),
		NetworkPolicies: make([]cluster.NetworkPolicy, 1),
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
	want := map[string]int{"workloads": 6, "pods": 9, "network": 5, "storage": 0, "config": 11, "events": 7}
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
	if len(got.Sections) != 7 || kinds != 18 {
		t.Errorf("左侧 %d 个分类、%d 类", len(got.Sections), kinds)
	}
	if ns := got.Sections[5].Kinds[2]; ns.Kind != "namespace" || ns.Group != "config" || ns.Count != 6 {
		t.Errorf("命名空间放在「策略与空间」、属于「配置」页签：%+v", ns)
	}
}
