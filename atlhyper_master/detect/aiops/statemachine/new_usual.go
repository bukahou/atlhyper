package statemachine

import (
	"context"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// LiveIncident 一起还在进行（警告、事件中）的事件在哪个集群、主体是谁；不在进行中时 ok 为假
func (sm *StateMachine) LiveIncident(incidentID string) (clusterID, subjectKey string, ok bool) {
	for id, c := range sm.allClusters() {
		if entry := c.live(incidentID); entry != nil {
			return id, entry.SubjectKey, true
		}
	}
	return "", "", false
}

func (c *clusterEntries) live(incidentID string) *aiops.StateMachineEntry {
	c.mu.RLock()
	defer c.mu.RUnlock()
	for _, entry := range c.entries {
		if entry.IncidentID == incidentID && incidentID != "" && isOpen(entry) {
			return entry
		}
	}
	return nil
}

// CloseNewUsual 人把这一起认作了新的平时：当场关闭（不是恢复，不进恢复观察），交给处理方之后才返回。
// 已经不在进行中时不动、返回假。⛔ 调用方要保证这时没有同一个集群的评估在走，不然那一轮算好的风险会马上另开一起
func (sm *StateMachine) CloseNewUsual(ctx context.Context, clusterID, incidentID string, what *aiops.NewUsualDetail) bool {
	c := sm.peek(clusterID)
	entry := c.live(incidentID)
	if entry == nil {
		return false
	}
	now := sm.clock()
	c.mu.Lock()
	from := entry.CurrentState
	entry.CurrentState = aiops.StateStable
	sm.emit(ctx, c, aiops.TransitionNewUsual, entry, from, nil, now, func(t *aiops.IncidentTransition) { t.NewUsual = what })
	delete(c.entries, entry.SubjectKey)
	c.mu.Unlock()
	sm.deliver(c)
	log.Info("事件已关闭（人认作了新的平时）", "cluster", clusterID, "subject", entry.SubjectKey, "incident", incidentID)
	return true
}
