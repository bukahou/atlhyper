package core

import (
	"maps"
	"slices"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// 计划内的中断到点了却读不到数据（aiops.OverdueCannotTell）：通知说的是「不知道好没好」。
// 数据回来之后还坏着的，再告诉订阅者一次（aiops.TransitionStillDown）；已经好了的走恢复。还坏没坏与复查计划内的中断同一个判断

// blindIncident 转成正常故障时读不到数据的一起
type blindIncident struct {
	clusterID, subject string
	detected           bool // 风险状态机开的：由引擎每轮看；其余由开它的条件模块看
}

// saw 这一轮看得到它断没断：记下时刻
func (x *expectedIncidents) saw(incidentID string, q aiops.InterruptionQuery) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if inc := x.active[incidentID]; inc != nil && q.State != aiops.InterruptionUnknown {
		inc.seenAt = q.Now
	}
}

// noteBlind 一起转成正常故障、原因是读不到数据：写上从什么时候起看不到，等数据回来。
// 只到警告的不等：还没告诉过人，升级时照常说
func (x *expectedIncidents) noteBlind(t *aiops.IncidentTransition, inc expectedIncident) {
	if t.Overdue.Reason != aiops.OverdueCannotTell {
		return
	}
	t.BlindFrom = inc.seenAt
	if t.ToState == aiops.StateIncident {
		x.putBlind(t.IncidentID, blindIncident{clusterID: inc.clusterID, subject: inc.subject, detected: inc.detected})
	}
}

// restoreBlind 主控重启：转过、还在进行的都先等着看一次。当时是不是因为读不到数据、说没说过还坏着，由通知按存着的那一条认，不会多说
func (x *expectedIncidents) restoreBlind(inc *aiops.Incident) {
	if inc.Expected != nil && inc.State == aiops.StateIncident {
		x.putBlind(inc.ID, blindIncident{clusterID: inc.ClusterID, subject: inc.Subject, detected: inc.Source == database.IncidentSourceDetected})
	}
}

func (x *expectedIncidents) putBlind(incidentID string, b blindIncident) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.blind == nil {
		x.blind = map[string]blindIncident{}
	}
	x.blind[incidentID] = b
}

// settleBlind 说过还坏着、好了、关闭了：不再等
func (x *expectedIncidents) settleBlind(t *aiops.IncidentTransition) {
	switch t.Kind {
	case aiops.TransitionStillDown, aiops.TransitionRecoveryStarted, aiops.TransitionClosed, aiops.TransitionClosedStale, aiops.TransitionNewUsual:
		x.mu.Lock()
		defer x.mu.Unlock()
		delete(x.blind, t.IncidentID)
	}
}

// blindIn 一个集群里风险状态机开的、在等数据回来的几起：事件号 → 主体键
func (x *expectedIncidents) blindIn(clusterID string) map[string]string {
	x.mu.Lock()
	defer x.mu.Unlock()
	out := map[string]string{}
	for id, b := range x.blind {
		if b.detected && b.clusterID == clusterID {
			out[id] = b.subject
		}
	}
	return out
}

// CouldNotTell 见 aiops.ExpectedInterruptions
func (e *engine) CouldNotTell(incidentID string) bool {
	e.expected.mu.Lock()
	defer e.expected.mu.Unlock()
	_, waiting := e.expected.blind[incidentID]
	return waiting
}

// confirmStillDown 每轮评估之后看一次在等数据回来的几起：这一轮看得到、还坏着的说一次
func (e *engine) confirmStillDown(clusterID string, risks map[string]*aiops.SubjectRisk) {
	blind := e.expected.blindIn(clusterID)
	for _, id := range sortedIDs(blind) {
		subject := blind[id]
		entry := e.sm.GetEntry(clusterID, subject)
		if entry != nil && entry.IncidentID == id && entry.CurrentState == aiops.StateIncident && e.detectedState(entry, risks[subject]) == aiops.InterruptionDown {
			e.sm.MarkStillDown(e.bgCtx, clusterID, subject, id, risks[subject])
		}
	}
}

func sortedIDs(incidents map[string]string) []string { return slices.Sorted(maps.Keys(incidents)) }

// detectedState 风险状态机开的这一起此刻还断不断：在恢复观察、风险已回落 = 恢复了；这一轮没有它的风险 = 不知道；其余 = 还断着
func (e *engine) detectedState(entry *aiops.StateMachineEntry, risk *aiops.SubjectRisk) aiops.InterruptionState {
	if _, _, clearing := e.sm.ClearingOf(entry.ClusterID, entry.SubjectKey, entry.IncidentID); clearing || entry.CurrentState == aiops.StateRecovery {
		return aiops.InterruptionUp
	}
	if risk == nil {
		return aiops.InterruptionUnknown
	}
	return aiops.InterruptionDown
}
