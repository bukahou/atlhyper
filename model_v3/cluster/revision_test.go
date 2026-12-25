package cluster

import (
	"testing"

	model_v3 "AtlHyper/model_v3"
)

// 现在要跑的那一版按版本号认：回滚复用旧的 ReplicaSet 时它的版本号更大；不是 Deployment 的、没有版本号的不算
func TestNewestReplicaSets(t *testing.T) {
	rs := func(kind, owner, name, revision string) ReplicaSet {
		return ReplicaSet{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: name, OwnerKind: kind, OwnerName: owner}, Revision: revision}
	}
	got := (&ClusterSnapshot{ReplicaSets: []ReplicaSet{
		rs("Deployment", "web", "web-a", "10"), rs("Deployment", "web", "web-b", "9"),
		rs("Deployment", "api", "api-a", ""), rs("Rollout", "cart", "cart-a", "3"),
	}}).NewestReplicaSets()
	if len(got) != 1 || got["shop/web"] == nil || got["shop/web"].Name != "web-a" {
		t.Errorf("版本号最大的那个（按数字比）：%+v", got)
	}
}

// StatefulSet 正在换到的版本；两个版本相同、状态没报、要人删才换的都不是在换
func TestStatefulSetRollingTo(t *testing.T) {
	sts := func(current, update, strategy string) *StatefulSet {
		s := &StatefulSet{Status: StatefulSetStatus{CurrentRevision: current, UpdateRevision: update}}
		if strategy != "" {
			s.Spec.UpdateStrategy = &UpdateStrategy{Type: strategy}
		}
		return s
	}
	for _, c := range []struct {
		s    *StatefulSet
		want string
	}{{sts("a", "b", ""), "b"}, {sts("a", "b", "RollingUpdate"), "b"}, {sts("b", "b", ""), ""}, {sts("", "b", ""), ""}, {sts("a", "b", "OnDelete"), ""}} {
		if got := c.s.RollingTo(); got != c.want {
			t.Errorf("%+v：%q，要 %q", c.s.Status, got, c.want)
		}
	}
	// 三个副本、只换序号 2 的：还没换时在换，换了之后停着
	for updated, want := range []string{"b", ""} {
		canary, partition := sts("a", "b", "RollingUpdate"), int32(2)
		canary.Spec.UpdateStrategy.Partition, canary.Summary.Replicas, canary.Status.UpdatedReplicas = &partition, 3, int32(updated)
		if got := canary.RollingTo(); got != want {
			t.Errorf("换了 %d 个：%q，要 %q", updated, got, want)
		}
	}
}
