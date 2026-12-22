package actions

import (
	"context"
	"encoding/json"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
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
	s.recordTimelineWith(ctx, row, at, status, actor, code, model.PlanStepExtra{})
}

// recordTimelineWith 同 recordTimeline，另带这一步的附带内容（被谁接管了）
func (s *PlanService) recordTimelineWith(ctx context.Context, row *database.ActionPlan, at time.Time, status, actor, code string, extra model.PlanStepExtra) {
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
	step := aiops.PlanStepDetail{PlanID: row.ID, Change: change.Kind, Actor: actor, Code: code, TakenOver: extra.TakenOver}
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

// recordAutoHeld 3 档白名单里的方案没有自动执行（要的几项没齐）：挂在事件上时记一条时间线，带上缺的几项。
// 记不下只留日志（审计里另有一条）
func (s *PlanService) recordAutoHeld(ctx context.Context, plan *model.ActionPlan, at time.Time, gaps []model.PlanNeedGap) {
	if s.timeline == nil || plan.IncidentID == "" {
		return
	}
	detail, err := json.Marshal(aiops.PlanStepDetail{PlanID: plan.ID, Change: plan.Change.Kind, Gaps: gaps})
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
