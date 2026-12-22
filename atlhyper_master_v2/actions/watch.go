package actions

import (
	"context"
	"errors"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"

	"github.com/google/uuid"
)

// noDataGrace 观察期满后读不到快照时最多再等多久（Master 刚重启时快照要等 Agent 推上来）
const noDataGrace = 10 * time.Minute

// tick 观察循环的一轮：先补写还没写进库的执行结果；该作废的待批准方案标已过期；观察中的逐轮判；改回去中的重试；
// 没人接着跑的「执行中」（停机或重启前留下的）按现值接上
func (s *PlanService) tick() {
	ctx, cancel := context.WithTimeout(s.ctx, watchTick)
	defer cancel()
	s.retryPendingResults(ctx)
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
		if row.Status == model.PlanExecuting {
			s.adopt(ctx, row.ID) // 先占执行权再重读：列表取出之后批准或后台任务可能已经把它做完了
			continue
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
			s.rollback(plan, "")
		}
	}
}

// judge 每轮判一次：只增不减的条件（重启、内存超限，从执行完成起数）随时可判没达标；其余期满才判。
// 有服务指标条件时先等滚动完成（记一步），从那一刻起盯 WatchSeconds，期满时按「滚动完成到期满」经 Agent 现查一次服务指标；
// 执行完成后 WatchSeconds 内一直没滚动完 → 按期满判（可用副本没达标）。
// 这一轮没有能拿来判的数据（见 judgeable）或读不到服务指标时不判，期满后最多顺延 noDataGrace；服务指标请求太少记「数据不够」，不改回
func (s *PlanService) judge(plan *model.ActionPlan) {
	countFrom := watchStart(plan)
	if countFrom.IsZero() {
		return
	}
	now := s.now()
	watch := time.Duration(plan.WatchSeconds) * time.Second
	rolloutDone := rolloutDoneAt(plan, countFrom)
	snap, err := s.snaps.GetSnapshot(plan.ClusterID)
	if err != nil {
		snap = nil
	}
	// 读不到、太旧、或对象那一类这一轮没采到：在不在、滚没滚完、副本与模板都不能认
	if !judgeable(snap, now, plan.Change.Target) {
		s.awaitData(plan, dueFrom(plan, countFrom, rolloutDone), watch, now, nil)
		return
	}
	// 同名删掉重建了：现在这个对象上的滚动、副本、指标都说明不了这次改动，也不改回去，停下等人看
	if targetReplaced(plan, snap) {
		s.transition(plan.ID, model.PlanWatching, model.PlanFailed, actorSystem, "", model.PlanCodeTargetReplaced)
		return
	}
	// 滚动完成不论从哪起盯都记一步：之后才建的 Pod 是被删掉重建的（重启、内存超限看不全）；从滚动完成起盯的从这一刻起算
	if rolloutDone.IsZero() && freshSince(snap, countFrom) && rolledOut(snap, plan.Change) {
		s.transition(plan.ID, model.PlanWatching, model.PlanWatching, actorSystem, "", model.PlanCodeRolloutDone)
		if plan.WatchFrom == model.WatchFromRolloutDone {
			return
		}
		rolloutDone = now
	}
	from := dueFrom(plan, countFrom, rolloutDone)
	due := now.Sub(from) >= watch
	var service map[readingKey]Reading
	if due && !rolloutDone.IsZero() { // 滚动完成过才有判定窗口（可能与进入观察落在同一秒，不能比时刻）
		service = s.readServiceCriteria(plan, from, now)
	}
	outcome, unmet, missing := evaluate(snap, plan.Change, plan.Criteria, countFrom, rolloutDone, due, service)
	switch {
	case missing:
		s.transition(plan.ID, model.PlanWatching, model.PlanFailed, actorSystem, "", model.PlanCodeTargetMissing)
	case outcome == OutcomePending:
		return
	case outcome == OutcomeMet:
		// 条件都满足也要看改动还在不在：GitOps 管的对象常被同步回 git 里的值，那样的「达标」不是这次改动的功劳
		if match, known := currentMatches(snap, plan.Change); known && !match {
			s.transition(plan.ID, model.PlanWatching, model.PlanFailed, actorSystem, "", model.PlanCodeChangedElsewhere)
			return
		}
		// 重启没有现值可比：没有执行回执、也没看到能对上这次下发的迹象时，达标不记在它头上
		if plan.Change.Kind == model.ChangeRestart && !s.restartConfirmed(plan, snap) {
			s.transition(plan.ID, model.PlanWatching, model.PlanFailed, actorSystem, "", model.PlanCodeRestartUnconfirmed)
			return
		}
		s.writeStepNow(plan.ID, model.PlanWatching, database.ActionPlanStep{At: now.UTC(), Status: model.PlanSucceeded, Actor: actorSystem,
			Code: model.PlanCodeCriteriaMet, ConfirmedBy: s.confirmedBy(plan, snap)})
	case outcome == OutcomeNoData:
		s.awaitData(plan, from, watch, now, unmet)
	case outcome == OutcomePartial:
		if now.Sub(from) >= watch+noDataGrace {
			s.failWatch(plan, now, model.PlanCodePodsRebuilt, unmet)
		}
	case outcome == OutcomeTooFew:
		s.failWatch(plan, now, model.PlanCodeTooFewRequests, unmet)
	default: // 没达标
		if plan.Reversible && plan.Before != nil {
			// 改回去之前与重启后接手同一处托管核对：已被接管就不改回、留给人；判不了归不归 HPA 管按没数据等
			switch t := takeoverOf(snap, plan.Change); {
			case t.managed():
				s.failWatch(plan, now, model.PlanCodeRollbackManaged, unmet)
				return
			case t == takeoverUnknown:
				s.awaitData(plan, from, watch, now, unmet)
				return
			}
			// 「改回去中」写成了才下发：写不进的这一轮不发（下一轮还在观察中，重判后再写）；
			// 影响 0 行 = 已被别处改成别的状态，以库里的为准，不发
			// 改回的指令号先记进「改回去中」这一步再下发：主控重启后能按它查到这一次发没发、结果如何
			cmdID := uuid.NewString()
			if ok, _ := s.writeStepNow(plan.ID, model.PlanWatching, database.ActionPlanStep{At: now.UTC(), Status: model.PlanRollingBack, Actor: actorSystem,
				CommandID: cmdID, Code: model.PlanCodeCriteriaNotMet, ConfirmedBy: s.confirmedBy(plan, snap), UnmetJSON: model.UnmetJSON(unmet)}); !ok {
				return
			}
			plan.Status = model.PlanRollingBack
			s.rollback(plan, cmdID)
			return
		}
		s.failWatch(plan, now, model.PlanCodeCriteriaNotMet, unmet)
	}
}

// failWatch 观察下了结论、没算达标、也不改回：记失败与原因，带上哪几条没达标或没法判
func (s *PlanService) failWatch(plan *model.ActionPlan, now time.Time, code string, unmet []model.PlanCriterionResult) {
	s.writeStepNow(plan.ID, model.PlanWatching, database.ActionPlanStep{At: now.UTC(), Status: model.PlanFailed, Actor: actorSystem, Code: code, UnmetJSON: model.UnmetJSON(unmet)})
}

// awaitData 这一轮没有能拿来判的数据：期满后最多顺延 noDataGrace，过了记 no_data（不改回，留给人看）；unmet 是读不到的那几条（整份数据都不能用时为空）
func (s *PlanService) awaitData(plan *model.ActionPlan, dueFrom time.Time, watch time.Duration, now time.Time, unmet []model.PlanCriterionResult) {
	if now.Sub(dueFrom) >= watch+noDataGrace {
		s.failWatch(plan, now, model.PlanCodeNoData, unmet)
	}
}

// dueFrom 观察期从哪起算：从滚动完成起盯的、已滚动完成时从那一刻，否则从进入观察
func dueFrom(plan *model.ActionPlan, countFrom, rolloutDone time.Time) time.Time {
	if plan.WatchFrom == model.WatchFromRolloutDone && !rolloutDone.IsZero() {
		return rolloutDone
	}
	return countFrom
}

// readServiceCriteria 期满时按判定窗口现查服务指标（每个服务一次）；查失败的为读不到（下一轮再查，期满后最多顺延 noDataGrace）
func (s *PlanService) readServiceCriteria(plan *model.ActionPlan, from, to time.Time) map[readingKey]Reading {
	out := map[readingKey]Reading{}
	if s.src.Services == nil {
		return out
	}
	ctx, cancel := context.WithTimeout(s.ctx, watchTick)
	defer cancel()
	stats := map[string]*apm.APMService{}
	for _, cr := range plan.Criteria {
		if !model.IsServiceCriterion(cr.Metric) {
			continue
		}
		ns, env := serviceOfCriterion(plan, cr)
		statsKey := cr.EntityKey + "|" + cr.Service
		st, seen := stats[statsKey]
		if !seen {
			var err error
			st, err = s.src.Services.ServiceStats(ctx, plan.ClusterID, ns, cr.Service, env, from, to)
			if err != nil {
				log.Warn("现查服务指标失败，下一轮再查", "plan", plan.ID, "service", cr.Service, "err", err)
				continue
			}
			stats[statsKey] = st
		}
		r := Reading{Known: true}
		if st != nil {
			r.Samples = st.SpanCount
			switch cr.Metric {
			case model.CriterionServiceP99:
				r.Value = st.P99Ms
			case model.CriterionServiceErrorRate:
				if st.SpanCount > 0 {
					r.Value = float64(st.ErrorCount) / float64(st.SpanCount)
				}
			}
		}
		out[readingKeyOf(cr)] = r
	}
	return out
}

// rollback 用批准时记下的原值改回去。先核对对象现值：已不是方案设的值（别处改过）就不覆盖，记失败等人看；
// 这一轮没有能拿来核对的数据（见 judgeable）下一轮再试；停机打断时留在改回去中，重启后由观察循环接着处理。
// intentCmd 非空：judge 刚把方案写成改回去中、那一步记了这个指令号、还没下发；
// 空：接着处理库里的「改回去中」（上一轮没做完、停机或重启前留下的），先按记下的改回指令核对（见 resumeRollback）
func (s *PlanService) rollback(plan *model.ActionPlan, intentCmd string) {
	if plan.Before == nil {
		s.transition(plan.ID, model.PlanRollingBack, model.PlanRollbackFailed, actorSystem, "", "")
		return
	}
	snap, err := s.snaps.GetSnapshot(plan.ClusterID)
	if err != nil || !judgeable(snap, s.now(), plan.Change.Target) {
		return
	}
	cmdID := intentCmd
	if cmdID == "" {
		var ok bool
		if cmdID, ok = s.resumeRollback(plan, snap); !ok {
			return
		}
	} else {
		// 下发的这一步自己再核对一次（judge 写意图之后可能换了快照）：接着改回去的核对在 resumeRollback 里
		if targetReplaced(plan, snap) {
			s.transition(plan.ID, model.PlanRollingBack, model.PlanFailed, actorSystem, "", model.PlanCodeTargetReplaced)
			return
		}
		switch t := takeoverOf(snap, plan.Change); {
		case t.managed():
			s.transition(plan.ID, model.PlanRollingBack, model.PlanFailed, actorSystem, "", model.PlanCodeRollbackManaged)
			return
		case t == takeoverUnknown:
			return // 留在改回去中，下一轮按记下的意图接着处理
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
	if err := s.runSync(s.ctx, plan, snap, *plan.Before, cmdID); err != nil {
		if s.ctx.Err() != nil {
			log.Info("停机打断了改回去，重启后接着处理", "plan", plan.ID)
			return
		}
		log.Warn("改回去失败", "plan", plan.ID, "err", err)
		code, stepCmd := errPlanCode(err), cmdID
		if errors.Is(err, errNotIssued) {
			code, stepCmd = model.PlanCodeNotIssued, ""
		}
		s.settleStep(plan.ID, model.PlanRollingBack, rollbackFailedStatus(code), stepCmd, code)
		return
	}
	s.settleStep(plan.ID, model.PlanRollingBack, model.PlanRolledBack, cmdID, "")
}

// adopt 没人接着跑的「执行中」（停机打断、或重启前留下的）：先占执行权（本进程正在批准或等结果的占不到，不碰），
// 再从库里重读——列表取出之后原来的任务可能已经做完、放掉了执行权，只接仍在执行中的。然后看对象现值：
// 重启这类不能重复、也不看现值的 → 按上一条指令的结果记失败或进观察（见 adoptRestart）；已是目标值 → 进观察；
// 还不是目标值 → 先核对上一条指令的结果、托管与原值再决定重发、进观察还是停下等人看（见 adoptNotYetApplied）；
// 读不到方案或快照、或这一轮没有能拿来核对的数据（见 judgeable）→ 下一轮再看
func (s *PlanService) adopt(ctx context.Context, id string) {
	if !s.markRunning(id) {
		return
	}
	handedOff := false
	defer func() {
		if !handedOff {
			s.unmarkRunning(id)
		}
	}()
	row, err := s.repo.Get(ctx, id)
	if err != nil {
		log.Error("重读执行中的方案失败，下一轮再看", "plan", id, "err", err)
		return
	}
	if row == nil || row.Status != model.PlanExecuting {
		return
	}
	plan, err := s.withSteps(ctx, row)
	if err != nil {
		log.Error("读方案失败", "plan", id, "err", err)
		return
	}
	if plan.Change.IsReadOnly() {
		handedOff = s.adoptCapture(plan) // 只读，重抓一次
		return
	}
	snap, err := s.snaps.GetSnapshot(plan.ClusterID)
	if err != nil || snap == nil {
		return
	}
	if plan.Change.Kind == model.ChangeRestart {
		s.adoptRestart(plan)
		return
	}
	if !judgeable(snap, s.now(), plan.Change.Target) {
		return
	}
	if targetReplaced(plan, snap) { // 同名删掉重建了：不重发、不进观察，停下等人看
		s.transition(plan.ID, model.PlanExecuting, model.PlanFailed, actorSystem, "", model.PlanCodeTargetReplaced)
		return
	}
	match, known := currentMatches(snap, plan.Change)
	switch {
	case match:
		s.transition(plan.ID, model.PlanExecuting, model.PlanWatching, actorSystem, "", model.PlanCodeResumed)
	case !known:
		s.transition(plan.ID, model.PlanExecuting, model.PlanFailed, actorSystem, "", model.PlanCodeTargetMissing)
	default:
		handedOff = s.adoptNotYetApplied(plan, snap)
	}
}

// watchStart 进入观察的时刻（最后一次进入 watching 的那一步；滚动完成那一步不算）：重启与内存超限从这一刻起数
func watchStart(plan *model.ActionPlan) time.Time {
	var at time.Time
	for _, st := range plan.Steps {
		if st.Status == model.PlanWatching && st.Code != model.PlanCodeRolloutDone {
			if t, err := time.Parse(time.RFC3339, st.At); err == nil {
				at = t
			}
		}
	}
	return at
}

// freshSince 快照是不是在 at 之后取的：进入观察前取的快照还是改动之前的样子，不能据此认滚动完成（没有取的时刻时照常认）
func freshSince(snap *cluster.ClusterSnapshot, at time.Time) bool {
	return snap.FetchedAt.IsZero() || !snap.FetchedAt.Before(at)
}

// rolloutDoneAt 进入观察之后滚动完成的时刻（说明为 rollout_done 的那一步）；还没滚动完为零值
func rolloutDoneAt(plan *model.ActionPlan, since time.Time) time.Time {
	var at time.Time
	for _, st := range plan.Steps {
		if st.Status == model.PlanWatching && st.Code == model.PlanCodeRolloutDone {
			if t, err := time.Parse(time.RFC3339, st.At); err == nil && !t.Before(since) {
				at = t
			}
		}
	}
	return at
}

// serviceOfCriterion 服务指标对的哪个服务：条件记着服务实体键时按它（服务的命名空间与环境）；
// 键里没有环境（没报环境、或环境进键之前建的方案）时环境不定（ServiceStats 只在一个环境有数据时取它）；
// 键认不出时按方案目标的命名空间（与以前一样）
func serviceOfCriterion(plan *model.ActionPlan, cr model.PlanCriterion) (namespace string, env *string) {
	if id, ok := aiops.ParseServiceKey(cr.EntityKey); ok && id.Name == cr.Service {
		if id.Env != "" {
			e := id.Env
			return id.Namespace, &e
		}
		return id.Namespace, nil
	}
	return plan.Change.Target.Namespace, nil
}
