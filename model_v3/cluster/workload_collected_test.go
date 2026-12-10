package cluster

import "testing"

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
