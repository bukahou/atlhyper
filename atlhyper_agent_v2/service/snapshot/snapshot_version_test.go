package snapshot

import (
	"testing"

	"AtlHyper/model_v3/cluster"
)

// 同一进程：标识不变、序号从 1 起逐份加 1；另起一个进程（新的编号器）标识不同、序号重新从 1 起
func TestSnapshotVersioner_RunAndSeq(t *testing.T) {
	var v snapshotVersioner
	first, second := &cluster.ClusterSnapshot{}, &cluster.ClusterSnapshot{}
	v.stamp(first)
	v.stamp(second)
	if first.AgentRunID == "" || first.AgentRunID != second.AgentRunID {
		t.Fatalf("同一进程的标识应相同且非空：%q %q", first.AgentRunID, second.AgentRunID)
	}
	if first.SnapshotSeq != 1 || second.SnapshotSeq != 2 {
		t.Errorf("序号应为 1、2：%d %d", first.SnapshotSeq, second.SnapshotSeq)
	}
	if len(first.AgentRunID) > 64 {
		t.Errorf("标识超过主控的长度上限：%d", len(first.AgentRunID))
	}

	var restarted snapshotVersioner
	third := &cluster.ClusterSnapshot{}
	restarted.stamp(third)
	if third.AgentRunID == first.AgentRunID || third.SnapshotSeq != 1 {
		t.Errorf("新进程应换标识、序号从 1 起：%q #%d", third.AgentRunID, third.SnapshotSeq)
	}
}
