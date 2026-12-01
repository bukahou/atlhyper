package actions

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
)

// tick 观察循环的一轮：观察期到了的判达标；没达标的改回去（能改回去的）或记失败；改回去中的重试
func (s *PlanService) tick() {
	ctx, cancel := context.WithTimeout(s.ctx, watchTick)
	defer cancel()
	rows, err := s.repo.List(ctx, database.ActionPlanQuery{Statuses: []string{model.PlanWatching, model.PlanRollingBack}})
	if err != nil {
		log.Error("读观察中的方案失败", "err", err)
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
		switch plan.Status {
		case model.PlanWatching:
			s.judge(ctx, plan)
		case model.PlanRollingBack:
			s.rollback(plan)
		}
	}
}

// judge 观察期到了才判；达标 succeeded，没达标转改回去或失败
func (s *PlanService) judge(ctx context.Context, plan *model.ActionPlan) {
	start := watchStart(plan)
	if start.IsZero() || s.now().Sub(start) < time.Duration(plan.WatchSeconds)*time.Second {
		return
	}
	snap, err := s.snaps.GetSnapshot(plan.ClusterID)
	if err != nil {
		log.Warn("读快照失败，下一轮再判", "plan", plan.ID, "err", err)
		return
	}
	if evaluate(snap, plan.Change, plan.Criteria, start) {
		s.transition(plan.ID, model.PlanWatching, model.PlanSucceeded, actorSystem, "", model.PlanCodeCriteriaMet)
		return
	}
	if plan.Reversible && plan.Before != nil {
		s.transition(plan.ID, model.PlanWatching, model.PlanRollingBack, actorSystem, "", model.PlanCodeCriteriaNotMet)
		plan.Status = model.PlanRollingBack
		s.rollback(plan)
		return
	}
	s.transition(plan.ID, model.PlanWatching, model.PlanFailed, actorSystem, "", model.PlanCodeCriteriaNotMet)
}

// rollback 用批准时记下的原值改回去
func (s *PlanService) rollback(plan *model.ActionPlan) {
	if plan.Before == nil {
		s.transition(plan.ID, model.PlanRollingBack, model.PlanRollbackFailed, actorSystem, "", "")
		return
	}
	cmdID, err := s.run(s.ctx, plan.ID, *plan.Before)
	if err != nil {
		log.Warn("改回去失败", "plan", plan.ID, "err", err)
		s.transition(plan.ID, model.PlanRollingBack, model.PlanRollbackFailed, actorSystem, cmdID, model.PlanCodeCommandFailed)
		return
	}
	s.transition(plan.ID, model.PlanRollingBack, model.PlanRolledBack, actorSystem, cmdID, "")
}

// watchStart 进入观察的时刻（最后一次进入 watching 的那一步）
func watchStart(plan *model.ActionPlan) time.Time {
	var at time.Time
	for _, st := range plan.Steps {
		if st.Status == model.PlanWatching {
			if t, err := time.Parse(time.RFC3339, st.At); err == nil {
				at = t
			}
		}
	}
	return at
}

// resume 重启前停在执行中的方案：不知道指令到底下没下，转入观察（从现在算），观察期满照常判，没达标照常改回去
func (s *PlanService) resume() {
	ctx, cancel := context.WithTimeout(s.ctx, 30*time.Second)
	defer cancel()
	rows, err := s.repo.List(ctx, database.ActionPlanQuery{Statuses: []string{model.PlanExecuting}})
	if err != nil {
		log.Error("读重启前的方案失败", "err", err)
		return
	}
	for _, row := range rows {
		s.transition(row.ID, model.PlanExecuting, model.PlanWatching, actorSystem, "", model.PlanCodeResumed)
	}
	if len(rows) > 0 {
		log.Info("接着观察重启前在执行的方案", "count", len(rows))
	}
}
