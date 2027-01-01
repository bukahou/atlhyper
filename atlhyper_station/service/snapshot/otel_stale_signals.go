package snapshot

import (
	"context"
	"time"

	"AtlHyper/model/cluster"
	"AtlHyper/model/slo"
)

// trackedOTelSignals 标沿用的几路（主控按它们判各路这一轮是不是真查到）：otelLists 里写了 marked 的
var trackedOTelSignals = markedLists(otelLists)

func markedLists(lists []otelList) []string {
	var names []string
	for _, list := range lists {
		if list.marked {
			names = append(names, list.name)
		}
	}
	return names
}

// ingressOrUnknown 查到了、一行都没有的入口统计：这段时间有样本的是没有请求，交空的一份；一个样本都没有的说不出有没有请求
// （没有入口、没抓它的指标），交 nil。主控据此分「没有请求」与「不知道」，空的一份照样送出去（SLOIngress 的 omitzero）
func ingressOrUnknown(list []slo.IngressSLO, coverage *slo.SLOWindowCoverage) []slo.IngressSLO {
	switch {
	case len(list) > 0:
		return list
	case coverage != nil && (coverage.LastAt != nil || len(coverage.IdleBackends) > 0):
		return []slo.IngressSLO{}
	}
	return nil
}

// otelSignalMemory 列表各路最后一次查到的时刻（只在刷新列表的轮次更新；命中缓存的轮次不动）
type otelSignalMemory struct {
	lastOK map[string]time.Time
}

// staleSignals 这一轮查询失败的几路：以前查到过的标沿用（restoreFailedFromPrev 换成了上一份），从没查到过的标不可用，
// 都带上这一路最后一次查到的时刻；查到的几路记下这一刻
func (m *otelSignalMemory) staleSignals(failed map[string]bool, now time.Time) []cluster.StaleKind {
	var out []cluster.StaleKind
	for _, signal := range trackedOTelSignals {
		if !failed[signal] {
			if m.lastOK == nil {
				m.lastOK = make(map[string]time.Time)
			}
			m.lastOK[signal] = now
			continue
		}
		out = append(out, cluster.StaleKind{Kind: signal, LastSuccessAt: m.lastOK[signal], Unavailable: m.lastOK[signal].IsZero()})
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
