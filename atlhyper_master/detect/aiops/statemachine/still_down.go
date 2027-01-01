package statemachine

import (
	"context"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// MarkStillDown 转成正常故障时读不到数据的一起，数据回来、还坏着：状态不变，发一次 still_down（带这一轮的风险）；条目已不是这一起时不做事
func (sm *StateMachine) MarkStillDown(ctx context.Context, clusterID, subjectKey, incidentID string, risk *aiops.SubjectRisk) {
	c := sm.peek(clusterID)
	if sm.markStillDownIn(ctx, c, subjectKey, incidentID, risk) {
		sm.deliver(c)
	}
}

func (sm *StateMachine) markStillDownIn(ctx context.Context, c *clusterEntries, subjectKey, incidentID string, risk *aiops.SubjectRisk) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry := c.entries[subjectKey]
	if entry == nil || entry.IncidentID != incidentID {
		return false
	}
	sm.emit(ctx, c, aiops.TransitionStillDown, entry, entry.CurrentState, risk, sm.clock())
	return true
}
