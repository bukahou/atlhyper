package changes

import (
	"reflect"
	"testing"

	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
)

func scopeSnapshot() *cluster.ClusterSnapshot {
	pod := func(name, kind, owner string) cluster.Pod {
		return cluster.Pod{Summary: cluster.PodSummary{Namespace: "shop", Name: name, OwnerKind: kind, OwnerName: owner}}
	}
	return &cluster.ClusterSnapshot{
		Pods: []cluster.Pod{
			pod("web-7c9-abc", "ReplicaSet", "web-7c9"),
			pod("cache-0", "StatefulSet", "cache"),
			pod("backup-123-p", "Job", "backup-123"),
			pod("store-0", "StoreCluster", "store-0"),
			pod("orphan-rs-1", "ReplicaSet", "orphan-rs"),
		},
		ReplicaSets: []cluster.ReplicaSet{
			{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "web-7c9", OwnerKind: "Deployment", OwnerName: "web"}},
			{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "orphan-rs"}},
		},
		Jobs: []cluster.Job{{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "backup-123", OwnerKind: "CronJob", OwnerName: "backup"}}},
	}
}

// 一个 Pod 的变更记在 Pod 自己（AtlHyper 下发的操作）与属主链上 AtlHyper 记变更的工作负载上；
// 链的顶端是 AtlHyper 不记录变更的对象（自定义资源、不属于 Deployment 的 ReplicaSet）时写明是哪一个
func TestPodScopeOf(t *testing.T) {
	snap := scopeSnapshot()
	cases := []struct {
		pod        string
		keys       []string
		unrecorded *cluster.OwnerRef
		custom     bool
	}{
		{"web-7c9-abc", []string{"shop/pod/web-7c9-abc", "shop/deployment/web"}, nil, false},
		{"cache-0", []string{"shop/pod/cache-0", "shop/statefulset/cache"}, nil, false},
		{"backup-123-p", []string{"shop/pod/backup-123-p", "shop/job/backup-123", "shop/cronjob/backup"}, nil, false},
		{"store-0", []string{"shop/pod/store-0"}, &cluster.OwnerRef{Kind: "StoreCluster", Name: "store-0"}, true},
		{"orphan-rs-1", []string{"shop/pod/orphan-rs-1"}, &cluster.OwnerRef{Kind: "ReplicaSet", Name: "orphan-rs"}, false},
	}
	for _, c := range cases {
		s, ok := PodScopeOf(snap, "shop", c.pod)
		if !ok {
			t.Fatalf("%s 没找到", c.pod)
		}
		if !reflect.DeepEqual(s.Keys, c.keys) || !reflect.DeepEqual(s.Unrecorded, c.unrecorded) || s.Custom() != c.custom {
			t.Errorf("%s：keys %v unrecorded %+v custom %v", c.pod, s.Keys, s.Unrecorded, s.Custom())
		}
	}
	if _, ok := PodScopeOf(snap, "shop", "nope"); ok {
		t.Error("没有的 Pod 应为没找到")
	}
	if _, ok := PodScopeOf(nil, "shop", "cache-0"); ok {
		t.Error("没有快照应为没找到")
	}
}

// Pod 所在的节点也在要查的对象里（节点重启、封锁记在节点上）；不知道在哪台节点时不加
func TestPodScopeOf_IncludesNode(t *testing.T) {
	snap := &cluster.ClusterSnapshot{Pods: []cluster.Pod{
		{Summary: cluster.PodSummary{Namespace: "shop", Name: "a", NodeName: "n1"}},
		{Summary: cluster.PodSummary{Namespace: "shop", Name: "b"}},
	}}
	s, ok := PodScopeOf(snap, "shop", "a")
	if !ok || len(s.Keys) != 2 || s.Keys[0] != "shop/pod/a" || s.Keys[1] != "_cluster/node/n1" {
		t.Errorf("Pod 自己 + 所在节点：%+v", s.Keys)
	}
	if s, _ := PodScopeOf(snap, "shop", "b"); len(s.Keys) != 1 {
		t.Errorf("不知道在哪台节点：%+v", s.Keys)
	}
}
