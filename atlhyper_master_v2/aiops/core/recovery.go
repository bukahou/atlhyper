// atlhyper_master_v2/aiops/core/recovery.go
// 服务恢复时刻在引擎里的一环：事件进入恢复观察时按这时的快照记下（与成员 K8s 事件同一条写入队列），复发时删掉；
// 事件页头的「服务恢复」优先读记下的，之后主体的 Pod 被换掉也不变
package core

import (
	"context"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

// recordRecovery 进入恢复观察（不是因为主体被删）：探测开的事件记下失败之后第一次打得开的那次探测；其余按这时的快照，
// 主体的 Pod 都就绪就记下最后一个就绪的时刻。复发：删掉上一段记下的
func (e *engine) recordRecovery(ctx context.Context, transition aiops.IncidentTransition) {
	if e.incidentStore == nil {
		return
	}
	switch transition.Kind {
	case aiops.TransitionRecurred:
		e.incidentStore.ClearRecovery(ctx, transition.IncidentID)
	case aiops.TransitionRecoveryStarted:
		if transition.SubjectGone {
			return
		}
		var snap *cluster.ClusterSnapshot
		if transition.ProbeOKAt.IsZero() {
			if e.store == nil {
				return
			}
			s, err := e.store.GetSnapshot(transition.ClusterID)
			if err != nil {
				return // 快照读不到：不记，页面照旧按到时的快照取
			}
			snap = s
		}
		if at, basis, ok := aiops.ObserveRecovery(transition.SubjectKey, snap, transition.ProbeOKAt); ok {
			e.incidentStore.ApplyRecovery(ctx, transition.IncidentID, at, basis)
		}
	}
}

// IncidentRecordedRecovery 见 aiops.Engine
func (e *engine) IncidentRecordedRecovery(ctx context.Context, incidentID string) *aiops.RecordedRecovery {
	if e.incidentStore == nil {
		return nil
	}
	return e.incidentStore.RecordedRecovery(ctx, incidentID)
}
