package cluster

import (
	"testing"
	"time"
)

// 这一类工作负载这一轮没采到（沿用上一轮或留空）时不可当真；别的类没采到不影响它；不认得的类型不可当真
func TestWorkloadsCollected(t *testing.T) {
	snap := &ClusterSnapshot{StaleKinds: []StaleKind{{Kind: StaleKindStatefulSets}, {Kind: StaleKindDaemonSets, Unavailable: true}, {Kind: "configmaps"}}}
	for kind, want := range map[string]bool{"Deployment": true, "StatefulSet": false, "DaemonSet": false, "Pod": false, "deployment": false} {
		if got := snap.WorkloadsCollected(kind); got != want {
			t.Errorf("%s：%v，要 %v", kind, got, want)
		}
	}
	if !(&ClusterSnapshot{}).WorkloadsCollected("StatefulSet") {
		t.Error("全部采到时可当真")
	}
}

// ReplicaSet（版本历史）这一轮没采到时不可当真；别的类没采到不影响它
func TestReplicaSetsCollected(t *testing.T) {
	if (&ClusterSnapshot{StaleKinds: []StaleKind{{Kind: StaleKindReplicaSets}}}).ReplicaSetsCollected() {
		t.Error("沿用上一轮：不可当真")
	}
	if !(&ClusterSnapshot{StaleKinds: []StaleKind{{Kind: StaleKindDeployments, Unavailable: true}}}).ReplicaSetsCollected() || !(&ClusterSnapshot{}).ReplicaSetsCollected() {
		t.Error("别的类没采到、全部采到：可当真")
	}
}

// 名下的 Pod 这一轮没采到时不可当真：Pod 没采到都不行；Deployment 的 Pod 经 ReplicaSet 归属，ReplicaSet 没采到也不行；
// StatefulSet / DaemonSet 直接看 Pod 的所有者，ReplicaSet 没采到不影响；别的类没采到不影响
func TestOwnedPodsCollected(t *testing.T) {
	stale := func(kinds ...string) *ClusterSnapshot {
		s := &ClusterSnapshot{}
		for _, k := range kinds {
			s.StaleKinds = append(s.StaleKinds, StaleKind{Kind: k})
		}
		return s
	}
	for _, c := range []struct {
		name  string
		snap  *ClusterSnapshot
		owner string
		want  bool
	}{
		{"全部采到", stale(), "Deployment", true},
		{"Pod 沿用上一轮", stale(StaleKindPods), "Deployment", false},
		{"Pod 沿用上一轮（StatefulSet）", stale(StaleKindPods), "StatefulSet", false},
		{"ReplicaSet 没采到：Deployment 的归属链断了", stale(StaleKindReplicaSets), "Deployment", false},
		{"ReplicaSet 没采到：StatefulSet 不经过它", stale(StaleKindReplicaSets), "StatefulSet", true},
		{"ReplicaSet 没采到：DaemonSet 不经过它", stale(StaleKindReplicaSets), "DaemonSet", true},
		{"别的类没采到", stale(StaleKindDeployments, "services", "configmaps"), "Deployment", true},
	} {
		if got := c.snap.OwnedPodsCollected(c.owner); got != c.want {
			t.Errorf("%s：%v，要 %v", c.name, got, c.want)
		}
	}
}

// 整份快照太旧：超过 SnapshotStaleAfter 没有新的算旧（恰好等于阈值不算）；没有取的时刻时不按新旧判
func TestSnapshotStaleAt(t *testing.T) {
	at := time.Date(2026, 12, 1, 5, 0, 0, 0, time.UTC)
	snap := &ClusterSnapshot{FetchedAt: at}
	for _, c := range []struct {
		name string
		now  time.Time
		want bool
	}{
		{"刚取的", at, false},
		{"一分钟前取的", at.Add(time.Minute), false},
		{"恰好到阈值", at.Add(SnapshotStaleAfter), false},
		{"超过阈值", at.Add(SnapshotStaleAfter + time.Second), true},
		{"十分钟前取的", at.Add(10 * time.Minute), true},
	} {
		if got := snap.StaleAt(c.now); got != c.want {
			t.Errorf("%s：%v，要 %v", c.name, got, c.want)
		}
	}
	if (&ClusterSnapshot{}).StaleAt(at) {
		t.Error("没有取的时刻：不按新旧判")
	}
}
