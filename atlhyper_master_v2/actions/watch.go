package actions

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
)

// noDataGrace 观察期满后读不到快照时最多再等多久（Master 刚重启时快照要等 Agent 推上来）
const noDataGrace = 10 * time.Minute

// tick 观察循环的一轮：该作废的待批准方案标已过期；观察中的逐轮判；改回去中的重试；
// 没人接着跑的「执行中」（停机或重启前留下的）按现值接上
func (s *PlanService) tick() {
	ctx, cancel := context.WithTimeout(s.ctx, watchTick)
	defer cancel()
	s.expireStale(ctx)
	rows, err := s.repo.List(ctx, database.ActionPlanQuery{Statuses: []string{model.PlanWatching, model.PlanRollingBack, model.PlanExecuting}})
	if err != nil {
		log.Error("读观察中的方案失败", "err", err)
		return
	}
	for _, row := range rows {
		if ctx.Err() != nil {
			return
		}
		if s.isRunning(row.ID) {
			continue // 本进程正在下发它
		}
		plan, err := s.withSteps(ctx, row)
		if err != nil {
			log.Error("读方案失败", "plan", row.ID, "err", err)
			continue
		}
		switch plan.Status {
		case model.PlanWatching:
			s.judge(plan)
		case model.PlanRollingBack:
			s.rollback(plan, true)
		case model.PlanExecuting:
			s.adopt(plan)
		}
	}
}

// judge 每轮判一次：只增不减的条件随时可判没达标；其余期满才判。读不到快照不判，期满后最多顺延 noDataGrace
func (s *PlanService) judge(plan *model.ActionPlan) {
	start := watchStart(plan)
	if start.IsZero() {
		return
	}
	elapsed := s.now().Sub(start)
	watch := time.Duration(plan.WatchSeconds) * time.Second
	snap, err := s.snaps.GetSnapshot(plan.ClusterID)
	if err != nil || snap == nil {
		if elapsed >= watch+noDataGrace {
			s.transition(plan.ID, model.PlanWatching, model.PlanFailed, actorSystem, "", model.PlanCodeNoData)
		}
		return
	}
	switch evaluate(snap, plan.Change, plan.Criteria, start, elapsed >= watch) {
	case verdictPending:
		return
	case verdictMet:
		// 条件都满足也要看改动还在不在：GitOps 管的对象常被同步回 git 里的值，那样的「达标」不是这次改动的功劳
		if match, known := currentMatches(snap, plan.Change); known && !match {
			s.transition(plan.ID, model.PlanWatching, model.PlanFailed, actorSystem, "", model.PlanCodeChangedElsewhere)
			return
		}
		s.transition(plan.ID, model.PlanWatching, model.PlanSucceeded, actorSystem, "", model.PlanCodeCriteriaMet)
	case verdictMissing:
		s.transition(plan.ID, model.PlanWatching, model.PlanFailed, actorSystem, "", model.PlanCodeTargetMissing)
	case verdictNotMet:
		if plan.Reversible && plan.Before != nil {
			s.transition(plan.ID, model.PlanWatching, model.PlanRollingBack, actorSystem, "", model.PlanCodeCriteriaNotMet)
			plan.Status = model.PlanRollingBack
			s.rollback(plan, false)
			return
		}
		s.transition(plan.ID, model.PlanWatching, model.PlanFailed, actorSystem, "", model.PlanCodeCriteriaNotMet)
	}
}

// rollback 用批准时记下的原值改回去。先核对对象现值：已不是方案设的值（别处改过）就不覆盖，记失败等人看；
// 读不到快照下一轮再试；停机打断时留在改回去中，重启后重试。
// resumed = 接着上一轮留下的「改回去中」：上一次的指令可能已经执行（停机时正在等结果），现值已是原值就记已改回
func (s *PlanService) rollback(plan *model.ActionPlan, resumed bool) {
	if plan.Before == nil {
		s.transition(plan.ID, model.PlanRollingBack, model.PlanRollbackFailed, actorSystem, "", "")
		return
	}
	snap, err := s.snaps.GetSnapshot(plan.ClusterID)
	if err != nil || snap == nil {
		return
	}
	if resumed {
		if reverted, known := currentMatches(snap, *plan.Before); known && reverted {
			s.transition(plan.ID, model.PlanRollingBack, model.PlanRolledBack, actorSystem, "", "")
			return
		}
	}
	match, known := currentMatches(snap, plan.Change)
	switch {
	case !known:
		s.transition(plan.ID, model.PlanRollingBack, model.PlanFailed, actorSystem, "", model.PlanCodeTargetMissing)
		return
	case !match:
		s.transition(plan.ID, model.PlanRollingBack, model.PlanFailed, actorSystem, "", model.PlanCodeChangedElsewhere)
		return
	}
	cmdID, err := s.runSync(s.ctx, plan, *plan.Before)
	if err != nil {
		if s.ctx.Err() != nil {
			log.Info("停机打断了改回去，重启后重试", "plan", plan.ID)
			return
		}
		log.Warn("改回去失败", "plan", plan.ID, "err", err)
		s.transition(plan.ID, model.PlanRollingBack, model.PlanRollbackFailed, actorSystem, cmdID, model.PlanCodeCommandFailed)
		return
	}
	s.transition(plan.ID, model.PlanRollingBack, model.PlanRolledBack, actorSystem, cmdID, "")
}

// adopt 没人接着跑的「执行中」（停机打断、或重启前留下的）：看对象现值。
// 已是目标值、或是重启这类不能重复的 → 进观察；还是原值且能重复下发 → 重新下发；读不到快照 → 下一轮再看
func (s *PlanService) adopt(plan *model.ActionPlan) {
	snap, err := s.snaps.GetSnapshot(plan.ClusterID)
	if err != nil || snap == nil {
		return
	}
	match, known := currentMatches(snap, plan.Change)
	switch {
	case plan.Change.Kind == model.ChangeRestart || match:
		s.transition(plan.ID, model.PlanExecuting, model.PlanWatching, actorSystem, "", model.PlanCodeResumed)
	case !known:
		s.transition(plan.ID, model.PlanExecuting, model.PlanFailed, actorSystem, "", model.PlanCodeTargetMissing)
	default:
		log.Info("重新下发重启前没做完的方案", "plan", plan.ID)
		s.relaunch(plan)
	}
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
