package actions

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// 改回去之后继续看：方案停在「已改回」（算结束，不挡同一对象上别的方案），另按与观察期同一套成功条件、同样长再盯一段（observe），
// 写下改回后恢复了没有。只看不动：不论结果如何都不再下发任何东西。

// tickAfterRollback 已改回、还在盯恢复没有的方案各判一轮。排在改回去之前跑：这一轮刚改回的，手上的快照还是改回之前的，下一轮再看
func (s *PlanService) tickAfterRollback(ctx context.Context) {
	rows, err := s.repo.List(ctx, database.ActionPlanQuery{Statuses: []string{model.PlanRolledBack}, AfterRollback: model.PlanAfterRollbackWatching})
	if err != nil {
		log.Error("读改回后还在盯的方案失败", "err", err)
		return
	}
	for _, row := range rows {
		if ctx.Err() != nil {
			return
		}
		plan, err := s.withSteps(ctx, row)
		if err != nil {
			log.Error("读方案失败", "plan", row.ID, "err", err)
			continue
		}
		s.followRollback(plan)
	}
}

// followRollback 每轮判一次改回去之后的那一段
func (s *PlanService) followRollback(plan *model.ActionPlan) {
	start := rolledBackAt(plan)
	if start.IsZero() || plan.Before == nil {
		return
	}
	now := s.now()
	// 又有别的方案在动这个对象：之后好不好都说明不了改回去的效果
	busy, err := s.repo.CountActive(s.ctx, plan.ClusterID, plan.Change.EntityKey(), model.PlanInFlight)
	if err != nil {
		log.Warn("查对象上有没有别的方案失败，这一轮不判改回后的结果", "plan", plan.ID, "err", err)
		return
	}
	if busy > 0 {
		s.concludeAfterRollback(plan, now, model.PlanAfterRollbackUnjudged, model.PlanCodeChangedElsewhere, nil)
		return
	}
	w := window{status: model.PlanRolledBack, start: start}
	if leftWatching(plan, w, now) { // 那一段没人看着：现在好不好说明不了改回去的效果
		s.concludeAfterRollback(plan, now, model.PlanAfterRollbackUnjudged, model.PlanCodeLeftTooLong, nil)
		return
	}
	o := s.observe(plan, w, now)
	switch o.verdict {
	case verdictWaiting:
		return
	case verdictUnjudged:
		s.concludeAfterRollback(plan, now, model.PlanAfterRollbackUnjudged, o.code, o.unmet)
		return
	}
	if !freshSince(o.snap, start) {
		return // 改回去之前取的快照：还看不到改回去的值
	}
	// 改回去之后又被别处写过、或现值已不是改回去的值（或容器已不在，比不了）：之后好不好不是改回去的效果
	if match, known := currentMatches(o.snap, *plan.Before); !known || !match || s.rewrittenBy(plan, o.snap) != nil {
		s.concludeAfterRollback(plan, now, model.PlanAfterRollbackUnjudged, model.PlanCodeChangedElsewhere, nil)
		return
	}
	if o.verdict == verdictMet {
		s.concludeAfterRollback(plan, now, model.PlanAfterRollbackRecovered, model.PlanCodeRollbackRecovered, nil)
		return
	}
	s.concludeAfterRollback(plan, now, model.PlanAfterRollbackNotRecovered, model.PlanCodeRollbackNotRecovered, o.unmet)
}

// concludeAfterRollback 记下改回去之后的结果（状态仍是已改回，追加一步）；写不进时还在盯，下一轮再判再写
func (s *PlanService) concludeAfterRollback(plan *model.ActionPlan, now time.Time, result, code string, unmet []model.PlanCriterionResult) {
	s.writeStepNow(plan.ID, model.PlanRolledBack, database.ActionPlanStep{At: now.UTC(), Status: model.PlanRolledBack, Actor: actorSystem, Code: code, UnmetJSON: model.UnmetJSON(unmet)},
		func(row *database.ActionPlan) { row.AfterRollback = result })
}

// rolledBackAt 改回去完成的时刻（状态为已改回、不带说明代码的那一步；之后的标记步与结论都带说明代码）；没有为零值
func rolledBackAt(plan *model.ActionPlan) time.Time {
	for i := len(plan.Steps) - 1; i >= 0; i-- {
		if st := plan.Steps[i]; st.Status == model.PlanRolledBack && st.Code == "" {
			at, _ := time.Parse(time.RFC3339, st.At)
			return at
		}
	}
	return time.Time{}
}

// afterRollbackTimeline 改回去之后的结果记进事件时间线的种类
var afterRollbackTimeline = map[string]string{
	model.PlanAfterRollbackRecovered:    aiops.TimelinePlanRollbackRecovered,
	model.PlanAfterRollbackNotRecovered: aiops.TimelinePlanRollbackNotRecovered,
	model.PlanAfterRollbackUnjudged:     aiops.TimelinePlanRollbackUnjudged,
}

// afterRollbackActivity 改回去之后的哪几种结果要通知：没恢复、没法判都要人看；恢复了的不另发
var afterRollbackActivity = map[string]aiops.ActivityKind{
	model.PlanAfterRollbackNotRecovered: aiops.ActivityPlanRollbackNotRecovered,
	model.PlanAfterRollbackUnjudged:     aiops.ActivityPlanRollbackUnjudged,
}

// timelineKindOf 方案的这一步记进事件时间线的种类；不记的为空串
func timelineKindOf(row *database.ActionPlan, status, code string) string {
	if code == model.PlanCodeRecoveredAfterTaken {
		return aiops.TimelinePlanRecoveredAfterTaken
	}
	if model.PlanWatchMarker(code) {
		return "" // 标记步（滚动完成、等控制器）只决定从哪起盯，不是一次新的执行
	}
	if status == model.PlanRolledBack && code != "" {
		return afterRollbackTimeline[row.AfterRollback]
	}
	return timelineKinds[status]
}

// activityKindOf 方案的这一步要不要通知、是哪一种
func activityKindOf(row *database.ActionPlan, status, code string) (aiops.ActivityKind, bool) {
	if model.PlanWatchMarker(code) {
		return "", false
	}
	if status == model.PlanRolledBack && code != "" {
		kind, notify := afterRollbackActivity[row.AfterRollback]
		return kind, notify
	}
	kind, notify := outcomeActivity[status]
	return kind, notify
}
