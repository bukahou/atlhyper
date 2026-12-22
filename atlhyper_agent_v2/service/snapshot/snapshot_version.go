package snapshot

import (
	"sync"

	"github.com/google/uuid"

	"AtlHyper/model_v3/cluster"
)

// snapshotVersioner 给快照编「进程标识 + 序号」。
// 进程标识在本进程第一次编号时取一次（重启即换）；序号从 1 起，每份组装好的快照加 1。
// 推送失败的那份序号照样用掉（序号可以有空缺，主控只看大小）
type snapshotVersioner struct {
	mu    sync.Mutex
	runID string
	seq   uint64
}

func (v *snapshotVersioner) stamp(snapshot *cluster.ClusterSnapshot) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.runID == "" {
		v.runID = uuid.NewString()
	}
	v.seq++
	snapshot.AgentRunID, snapshot.SnapshotSeq = v.runID, v.seq
}
