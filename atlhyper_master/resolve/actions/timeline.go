package actions

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// timelineKinds 方案的哪几步记进事件时间线（改回去的中间一步、作废、只要方案不记）
var timelineKinds = map[string]string{
	model.PlanExecuting:      aiops.TimelinePlanApproved,
	model.PlanWatching:       aiops.TimelinePlanExecuted,
	model.PlanSucceeded:      aiops.TimelinePlanSucceeded,
	model.PlanFailed:         aiops.TimelinePlanFailed,
	model.PlanRolledBack:     aiops.TimelinePlanRolledBack,
	model.PlanRollbackFailed: aiops.TimelinePlanRollbackFailed,
	model.PlanWithdrawn:      aiops.TimelinePlanWithdrawn,
}

// recordTimeline 方案在 at 到了 status 这一步（与步骤表同一个时刻）：挂在事件上时记一条时间线（actor 只在批准与撤回那一步给）。
// 记不下只留日志、不影响方案本身：方案的步骤表才是这些事实的出处
func (s *PlanService) recordTimeline(ctx context.Context, row *database.ActionPlan, at time.Time, status, actor, code string) {
	s.recordTimelineWith(ctx, row, at, status, actor, code, stepFacts{})
}

// stepFacts 时间线上这一步另带的：附带内容（被谁接管了）、说的那条指令执行没有（model.PlanExec*）
type stepFacts struct {
	extra     model.PlanStepExtra
	execution string
}

// recordTimelineWith 同 recordTimeline，另带 facts
func (s *PlanService) recordTimelineWith(ctx context.Context, row *database.ActionPlan, at time.Time, status, actor, code string, facts stepFacts) {
	kind := timelineKindOf(row, status, code)
	if kind == "" || s.timeline == nil || row.IncidentID == "" {
		return
	}
	if status == model.PlanExecuting && code == model.PlanCodeResumed {
		return // 重启后接着做（抓剖析重抓）：不是又一次批准
	}
	var change model.PlanChange
	if err := json.Unmarshal([]byte(row.ChangeJSON), &change); err != nil {
		log.Warn("方案的改动读不出来，时间线没记", "plan", row.ID, "err", err)
		return
	}
	step := aiops.PlanStepDetail{PlanID: row.ID, Change: change.Kind, Actor: actor, Code: code, TakenOver: facts.extra.TakenOver, Execution: facts.execution}
	if status == model.PlanExecuting { // 批准那一刻缺的几项（改版前、没记的为 null）
		if gaps, err := parseGaps(row.ApprovalGapsJSON); err == nil && gaps != nil {
			step.Gaps = gaps
		}
	}
	detail, err := json.Marshal(step)
	if err != nil {
		log.Warn("方案的时间线没记", "plan", row.ID, "err", err)
		return
	}
	entry := &database.AIOpsIncidentTimeline{IncidentID: row.IncidentID, Timestamp: at, EventType: kind, EntityKey: row.TargetKey, Detail: string(detail)}
	if err := s.timeline.AddTimeline(ctx, entry); err != nil {
		log.Warn("方案的一步没记进事件时间线", "plan", row.ID, "incident", row.IncidentID, "kind", kind, "err", err)
	}
}

// recordAutoHeld 3 档白名单里的方案没有自动执行：挂在事件上时记一条时间线，写明原因（code；要的几项没齐时 code 为空串、带上缺的几项）。
// 同一起事件里，同一个对象、同一种改动、同一个原因只记一条（每次调查都会再给一份，原因往往一样）。记不下只留日志
func (s *PlanService) recordAutoHeld(ctx context.Context, plan *model.ActionPlan, at time.Time, code string, gaps []model.PlanNeedGap) {
	if s.timeline == nil || plan.IncidentID == "" {
		return
	}
	held := aiops.PlanStepDetail{PlanID: plan.ID, Change: plan.Change.Kind, Code: code, Gaps: gaps}
	if s.heldBefore(ctx, plan, held) {
		return
	}
	detail, err := json.Marshal(held)
	if err != nil {
		log.Warn("没有自动执行的时间线没记", "plan", plan.ID, "err", err)
		return
	}
	entry := &database.AIOpsIncidentTimeline{IncidentID: plan.IncidentID, Timestamp: at, EventType: aiops.TimelinePlanAutoHeld,
		EntityKey: plan.Change.EntityKey(), Detail: string(detail)}
	if err := s.timeline.AddTimeline(ctx, entry); err != nil {
		log.Warn("没有自动执行没记进事件时间线", "plan", plan.ID, "incident", plan.IncidentID, "err", err)
	}
}

// heldBefore 这起事件里已经记过同一个对象、同一种改动、同一个原因；读不到时按没记过（宁可多一条，不漏）
func (s *PlanService) heldBefore(ctx context.Context, plan *model.ActionPlan, held aiops.PlanStepDetail) bool {
	rows, err := s.timeline.GetTimeline(ctx, plan.IncidentID)
	if err != nil {
		log.Warn("读事件时间线失败，没有自动执行的原因照记", "plan", plan.ID, "incident", plan.IncidentID, "err", err)
		return false
	}
	return slices.ContainsFunc(rows, func(r *database.AIOpsIncidentTimeline) bool {
		if r.EventType != aiops.TimelinePlanAutoHeld || r.EntityKey != plan.Change.EntityKey() {
			return false
		}
		var d aiops.PlanStepDetail
		return json.Unmarshal([]byte(r.Detail), &d) == nil && d.Change == held.Change && d.Code == held.Code && slices.Equal(d.Gaps, held.Gaps)
	})
}
