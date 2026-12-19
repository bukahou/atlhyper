package conformance

import (
	"sync"

	"AtlHyper/common/logger"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

var log = logger.Module("Conformance")

// Memory 各集群最近一次的体检完整结果（只在内存里，不落库）。满足 processor.SnapshotEnricher：
// 快照进 DataHub 之前，把只带时刻与摘要的那几份补成记下的完整结果，读快照的各处看到的都是完整的
type Memory struct {
	mu     sync.Mutex
	latest map[string]*apm.ConformanceReport
}

// NewReportMemory 创建体检结果的记忆
func NewReportMemory() *Memory {
	return &Memory{latest: map[string]*apm.ConformanceReport{}}
}

// EnrichSnapshot 带完整结果的记下；只带时刻与摘要的、摘要与记下的相同时补成记下的（时刻用这一份的），
// 不同时沿用记下的（带完整结果的那一份没送到，等 Agent 下次带）；没有记下的就原样（= 还没到）。
// 快照不带体检（旧版 Agent）时忘掉这个集群记下的
func (m *Memory) EnrichSnapshot(clusterID string, snap *cluster.ClusterSnapshot) {
	if snap == nil || snap.OTel == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	got := snap.OTel.Conformance
	switch {
	case got == nil:
		if _, ok := m.latest[clusterID]; ok {
			delete(m.latest, clusterID)
			log.Info("这个集群的快照不再带接入体检，忘掉记下的结果", "cluster", clusterID)
		}
	case got.Full:
		if prev := m.latest[clusterID]; prev == nil || prev.Digest != got.Digest {
			log.Info("收到接入体检结果", "cluster", clusterID, "services", len(got.Services), "checkedAt", got.CheckedAt)
		}
		m.latest[clusterID] = got
	default:
		prev := m.latest[clusterID]
		if prev == nil {
			return
		}
		if prev.Digest == got.Digest && got.CheckedAt.After(prev.CheckedAt) {
			// 已进 DataHub 的快照共用记下的那一份：换一份新的，不改它
			updated := *prev
			updated.CheckedAt = got.CheckedAt
			prev = &updated
			m.latest[clusterID] = prev
		}
		snap.OTel.Conformance = prev
	}
}
