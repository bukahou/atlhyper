package convert

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
)

// ownedPod 一个 ReplicaSet 下面的 Pod；ready 为假时是被节点赶走的（gone 是它没了的时刻）
func ownedPod(name, rs string, created time.Time, ready bool, gone time.Time) cluster.Pod {
	p := cluster.Pod{Summary: cluster.PodSummary{Name: name, Namespace: "shop", OwnerKind: "ReplicaSet", OwnerName: rs, CreatedAt: created}}
	if ready {
		p.Status = cluster.PodStatus{Phase: "Running", Ready: "1/1", Conditions: []cluster.PodCondition{{Type: "Ready", Status: "True"}}}
		p.Containers = []cluster.PodContainerDetail{{Name: "app", State: "running", Ready: true}}
		return p
	}
	p.Status = cluster.PodStatus{Phase: "Failed", Ready: "0/1", Reason: "Evicted", StarvedResource: "ephemeral-storage",
		Conditions: []cluster.PodCondition{{Type: "Ready", Status: "False", LastTransitionTime: gone.Format(time.RFC3339)}}}
	p.Containers = []cluster.PodContainerDetail{{Name: "app", State: "terminated", StateReason: "ContainerStatusUnknown"}}
	return p
}

// 被赶走的 Pod：说被驱逐与缺哪样资源，不说「出错退出」「状态不明」；替它的已经在跑时不算不正常，还没有的照旧是红的
func TestReplacedPods(t *testing.T) {
	t0 := time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)
	gone := t0.Add(5 * time.Hour)
	shell := func(rs string) cluster.Pod { return ownedPod("web-old", rs, t0, false, gone) }
	rss := []cluster.ReplicaSet{
		{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "web-1", OwnerKind: "Deployment", OwnerName: "web"}},
		{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "web-2", OwnerKind: "Deployment", OwnerName: "web"}},
	}
	for name, c := range map[string]struct {
		pods []cluster.Pod
		want model.StatusLevel
	}{
		"替它的在跑":        {[]cluster.Pod{shell("web-1"), ownedPod("web-new", "web-1", gone.Add(time.Second), true, gone)}, model.StatusInfo},
		"之后又发了新版本":     {[]cluster.Pod{shell("web-1"), ownedPod("web-new", "web-2", gone.Add(time.Hour), true, gone)}, model.StatusInfo},
		"只有以前就在的另一个副本": {[]cluster.Pod{shell("web-1"), ownedPod("web-other", "web-1", t0.Add(time.Second), true, gone)}, model.StatusError},
		"新的又被赶走了":      {[]cluster.Pod{shell("web-1"), ownedPod("web-new", "web-1", gone.Add(time.Second), false, gone.Add(time.Minute))}, model.StatusError},
		"在跑的是别的工作负载的":  {[]cluster.Pod{shell("web-1"), ownedPod("api-new", "api-1", gone.Add(time.Second), true, gone)}, model.StatusError},
		"没有上层、没有谁会来替它": {[]cluster.Pod{func() cluster.Pod { p := shell(""); p.Summary.OwnerKind = ""; return p }(), ownedPod("web-new", "web-1", gone.Add(time.Second), true, gone)}, model.StatusError},
	} {
		snap := &cluster.ClusterSnapshot{Pods: c.pods, ReplicaSets: rss}
		item := PodItems(snap.Pods, cluster.FindReplacedPods(snap))[0]
		if item.StatusLevel != c.want || item.StatusReason != "EvictedDisk" {
			t.Errorf("%s：%s / %s，应为 %s / EvictedDisk", name, item.StatusLevel, item.StatusReason, c.want)
		}
		shells := 0
		for i := range c.pods {
			if PodShownLevel(&c.pods[i], cluster.FindReplacedPods(snap)) == model.StatusError {
				shells++
			}
		}
		if n := AbnormalCounts(snap)["pod"]; n == nil || *n != shells {
			t.Errorf("%s：清单旁边写着几个不正常 = %v，应为 %d", name, n, shells)
		}
	}
}
