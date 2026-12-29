package snapshot

import (
	"context"
	"time"

	"AtlHyper/model_v3/cluster"
)

// trackedOTelSignals 标沿用的几路（主控按它们判各路这一轮是不是真查到）
var trackedOTelSignals = []string{
	cluster.OTelSignalAPMServices, cluster.OTelSignalLogs, cluster.OTelSignalRuntime,
	cluster.OTelSignalNodeMetrics, cluster.OTelSignalIngressSLO, cluster.OTelSignalTopology,
}

// otelSignalPresent 这一路在快照里有没有数据（补回上一份之后：没有 = 查询失败且没有上一份可沿用）
func otelSignalPresent(snap *cluster.OTelSnapshot, signal string) bool {
	switch signal {
	case cluster.OTelSignalAPMServices:
		return snap.APMServices != nil
	case cluster.OTelSignalLogs:
		return snap.LogsSummary != nil
	case cluster.OTelSignalRuntime:
		return snap.RuntimeNow != nil
	case cluster.OTelSignalNodeMetrics:
		return snap.MetricsNodes != nil
	case cluster.OTelSignalIngressSLO:
		return snap.SLOIngress != nil
	case cluster.OTelSignalTopology:
		return snap.APMTopology != nil
	}
	return false
}

// otelSignalMemory 列表各路最后一次查到的时刻（只在刷新列表的轮次更新；命中缓存的轮次不动）
type otelSignalMemory struct {
	lastOK map[string]time.Time
}

// staleSignals 这一轮查询失败的几路：补回了上一份的标沿用，没有可沿用的标不可用，都带上这一路最后一次查到的时刻；
// 查到的几路记下这一刻。须在补回上一份（restoreMissingFromPrev）之后调用
func (m *otelSignalMemory) staleSignals(failed map[string]bool, snap *cluster.OTelSnapshot, now time.Time) []cluster.StaleKind {
	var out []cluster.StaleKind
	for _, signal := range trackedOTelSignals {
		if !failed[signal] {
			if m.lastOK == nil {
				m.lastOK = make(map[string]time.Time)
			}
			m.lastOK[signal] = now
			continue
		}
		out = append(out, cluster.StaleKind{Kind: signal, LastSuccessAt: m.lastOK[signal], Unavailable: !otelSignalPresent(snap, signal)})
	}
	return out
}

// storeReadiness 存监控数据的库从启动起就绪过没有
type storeReadiness interface {
	Ready(ctx context.Context) bool
}

// storeNotReady 存储从启动起还没就绪过时的那一份：各路都标没查到，一个数都没有。
// 主控据此说「查不了」：不当成没有服务、没有请求，也不当成没有装
func (s *snapshotService) storeNotReady() *cluster.OTelSnapshot {
	snap := &cluster.OTelSnapshot{NodeAgentsInstalled: s.nodeAgents}
	for _, signal := range trackedOTelSignals {
		snap.StaleSignals = append(snap.StaleSignals, cluster.StaleKind{Kind: signal, Unavailable: true})
	}
	return snap
}
