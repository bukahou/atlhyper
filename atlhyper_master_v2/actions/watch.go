package actions

import (
	"context"
	"errors"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/intake/mq"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"

	"github.com/google/uuid"
)

// tick 观察循环的一轮：先补写还没写进库的执行结果；该作废的待批准方案标已过期；观察中的逐轮判；改回去中的重试；已改回的接着看恢复没有；
// 没人接着跑的「执行中」（停机或重启前留下的）按现值接上
func (s *PlanService) tick() {
	ctx, cancel := context.WithTimeout(s.ctx, watchTick)
	defer cancel()
	s.retryPendingResults(ctx)
	s.expireStale(ctx)
	s.tickAfterRollback(ctx)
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
			if s.withdrawIfMoot(ctx, row) {
				continue
			}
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

// judge 每轮判一次（怎么判见 observe）：达标记达标；没达标、知道改动执行过、能改回的改回去；没法判的记失败，不改回。
// 没有执行回执（或两份相反）的，没达标也不改回：记失败、标待核实（见 verify.go）；搁置太久的同样不改回（见 left_too_long.go）
func (s *PlanService) judge(plan *model.ActionPlan) {
	start := watchStart(plan)
	if start.IsZero() {
		return
	}
	now := s.now()
	// 进观察时结果没回来、之后才收到失败的回执：那条指令没改过东西，现值正好相符也不是它做成的，不往下判、不改回去
	if cmdID, code := s.lateFailure(plan); code != "" {
		s.writeStepNow(plan.ID, model.PlanWatching, database.ActionPlanStep{At: now.UTC(), Status: model.PlanFailed, Actor: actorSystem, CommandID: cmdID, Code: code})
		return
	}
	// 对象被别处接管了：不等期满，停下交给人（这时的好坏已说不上是不是这次改动的）
	snap, err := s.snaps.GetSnapshot(plan.ClusterID)
	if err != nil {
		snap = nil
	}
	if code, by := s.movedOn(plan, snap, start); code != "" {
		s.failWatch(plan, observation{snap: snap}, now, code, nil, by)
		return
	}
	w := window{status: model.PlanWatching, start: start}
	left := leftWatching(plan, w, now)
	if left && !rolloutSeen(plan, w) {
		s.failWatch(plan, observation{snap: snap}, now, model.PlanCodeLeftTooLong, nil, nil)
		return
	}
	o := s.observe(plan, w, now)
	switch o.verdict {
	case verdictWaiting:
		return
	case verdictUnjudged:
		if left && !targetGone(o.code) {
			o.code = model.PlanCodeLeftTooLong
		}
		s.failWatch(plan, o, now, o.code, o.unmet, nil)
		return
	case verdictMet:
		// 条件都满足也要看改动还在不在：GitOps 管的对象常被同步回 git 里的值，那样的「达标」不是这次改动的功劳
		if match, known := currentMatches(o.snap, plan.Change); known && !match {
			s.failWatch(plan, o, now, model.PlanCodeChangedElsewhere, nil, nil)
			return
		}
		// 重启没有现值可比：没有执行回执、也没看到能对上这次下发的迹象时，达标不记在它头上
		if plan.Change.Kind == model.ChangeRestart && !s.restartConfirmed(plan, o.snap) {
			s.failWatch(plan, o, now, model.PlanCodeRestartUnconfirmed, nil, nil)
			return
		}
		s.writeStepNow(plan.ID, model.PlanWatching, database.ActionPlanStep{At: now.UTC(), Status: model.PlanSucceeded, Actor: actorSystem,
			Code: model.PlanCodeCriteriaMet, ConfirmedBy: s.confirmedBy(plan, o.snap)})
		return
	}
	// 没达标
	if left {
		s.failWatch(plan, o, now, model.PlanCodeLeftTooLong, o.unmet, nil)
		return
	}
	switch s.receiptOf(plan, o.snap) {
	case receiptUnread:
		if o.graceOver {
			s.failWatch(plan, o, now, model.PlanCodeResultUnverified, o.unmet, nil)
		}
		return
	case receiptMissing:
		s.failWatch(plan, o, now, model.PlanCodeResultUnverified, o.unmet, nil)
		return
	}
	if !plan.Reversible || plan.Before == nil {
		s.failWatch(plan, o, now, model.PlanCodeCriteriaNotMet, o.unmet, nil)
		return
	}
	// 原来的事件已结束、同一对象又另开了一起：看完就好，不去动新事件正在看的对象
	switch held, unknown := s.reopenHold(plan); {
	case held:
		s.failWatch(plan, o, now, model.PlanCodeIncidentReopened, o.unmet, nil)
		return
	case unknown:
		if o.graceOver {
			s.failWatch(plan, o, now, model.PlanCodeNoData, o.unmet, nil)
		}
		return
	}
	// 改回去之前与重启后接手同一处托管核对：已被接管就不改回、留给人；判不了归不归 HPA 管按没数据等
	switch t := takeoverOf(o.snap, plan.Change); {
	case t.managed():
		s.failWatch(plan, o, now, model.PlanCodeRollbackManaged, o.unmet, managedBy(o.snap, plan.Change))
		return
	case t == takeoverUnknown:
		if o.graceOver {
			s.failWatch(plan, o, now, model.PlanCodeNoData, o.unmet, nil)
		}
		return
	}
	// 「改回去中」写成了才下发：写不进的这一轮不发（下一轮还在观察中，重判后再写）；
	// 影响 0 行 = 已被别处改成别的状态，以库里的为准，不发
	// 改回的指令号先记进「改回去中」这一步再下发：主控重启后能按它查到这一次发没发、结果如何
	cmdID := uuid.NewString()
	if ok, _ := s.writeStepNow(plan.ID, model.PlanWatching, database.ActionPlanStep{At: now.UTC(), Status: model.PlanRollingBack, Actor: actorSystem,
		CommandID: cmdID, Code: model.PlanCodeCriteriaNotMet, ConfirmedBy: s.confirmedBy(plan, o.snap), UnmetJSON: model.UnmetJSON(o.unmet)}); !ok {
		return
	}
	plan.Status = model.PlanRollingBack
	s.rollback(plan, cmdID)
}

// failWatch 观察下了结论、没算达标、也不改回：记失败与原因，带上哪几条没达标或没法判；改动执行没执行也不知道的标待核实
func (s *PlanService) failWatch(plan *model.ActionPlan, o observation, now time.Time, code string, unmet []model.PlanCriterionResult, by *model.PlanTakenOver) {
	verify, extra := "", model.PlanStepExtra{TakenOver: by}
	switch {
	case s.receiptOf(plan, o.snap) != receiptKnown:
		verify = model.PlanVerifyResultUnknown
	case code == model.PlanCodeLeftTooLong:
		verify = model.PlanVerifyLeftTooLong
	}
	s.writeStepNow(plan.ID, model.PlanWatching, database.ActionPlanStep{At: now.UTC(), Status: model.PlanFailed, Actor: actorSystem, Code: code, UnmetJSON: model.UnmetJSON(unmet), DetailJSON: extra.JSON()}, needsVerification(verify))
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
		if by := replacedBy(plan, snap); by != nil {
			s.fail(plan.ID, model.PlanRollingBack, "", model.PlanCodeTargetReplaced, "", by)
			return
		}
		switch t := takeoverOf(snap, plan.Change); {
		case t.managed():
			s.fail(plan.ID, model.PlanRollingBack, "", model.PlanCodeRollbackManaged, "", managedBy(snap, plan.Change))
			return
		case t == takeoverUnknown:
			return // 留在改回去中，下一轮按记下的意图接着处理
		}
	}
	match, known := currentMatches(snap, plan.Change)
	switch {
	case !known:
		s.fail(plan.ID, model.PlanRollingBack, "", goneCode(snap, plan.Change), "", nil)
		return
	case !match:
		s.transition(plan.ID, model.PlanRollingBack, model.PlanFailed, actorSystem, "", model.PlanCodeChangedElsewhere)
		return
	}
	if by := s.rewrittenBy(plan, snap); by != nil { // 值还对得上，但已被别处写过一遍：不是方案留下的那个值了
		s.fail(plan.ID, model.PlanRollingBack, "", model.PlanCodeChangedElsewhere, "", by)
		return
	}
	// 占住执行权再下发；结果在后台等（最长 commandTimeout），等的期间观察循环不碰这个方案、照常判别的
	if !s.markRunning(plan.ID) {
		return
	}
	if err := s.issue(s.ctx, refFor(plan, snap), *plan.Before, cmdID, 0); err != nil {
		defer s.unmarkRunning(plan.ID)
		s.settleRollback(plan.ID, cmdID, fmt.Errorf("%w: %w", errNotIssued, err))
		return
	}
	s.awaitResult(plan.ID, cmdID, s.settleRollback)
}

// settleRollback 按改回去的结果迁状态：停机打断的留在改回去中，重启后接着处理；结果没回来、或没法确认写没写上的留在改回去中，
// 下一轮按现值与指令号核对（见 resumeRollback）；其余按失败或已改回记
func (s *PlanService) settleRollback(id, cmdID string, err error) {
	switch {
	case err == nil:
		s.settleStep(id, model.PlanRollingBack, model.PlanRolledBack, cmdID, "")
	case s.ctx.Err() != nil:
		log.Info("停机打断了改回去，重启后接着处理", "plan", id)
	case errors.Is(err, errWriteUnverified), errors.Is(err, mq.ErrWaitTimeout):
		log.Warn("改回去的指令结果没回来或 Station 没法确认写没写上，留在改回去中，下一轮按现值与指令号核对", "plan", id, "err", err)
	default:
		log.Warn("改回去失败", "plan", id, "err", err)
		code, stepCmd := errPlanCode(err), cmdID
		if errors.Is(err, errNotIssued) {
			code, stepCmd = model.PlanCodeNotIssued, ""
		}
		s.settleStep(id, model.PlanRollingBack, rollbackFailedStatus(code), stepCmd, code)
	}
}

// adopt 没人接着跑的「执行中」（停机打断、或重启前留下的）：先占执行权（本进程正在批准或等结果的占不到，不碰），
// 再从库里重读——列表取出之后原来的任务可能已经做完、放掉了执行权，只接仍在执行中的。然后看对象现值：
// 重启这类不能重复、也不看现值的，与已是目标值的 → 按上一条指令的结果记失败或进观察（见 adoptByPrevious）；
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
		if leftSince(lastIssueAt(plan), s.now()) {
			s.fail(plan.ID, model.PlanExecuting, "", model.PlanCodeLeftTooLong, "", nil) // 当时的现场早就没了，不再去抓
			return
		}
		handedOff = s.adoptCapture(plan) // 只读，重抓一次
		return
	}
	snap, err := s.snaps.GetSnapshot(plan.ClusterID)
	if err != nil || snap == nil {
		return
	}
	if plan.Change.Kind == model.ChangeRestart {
		s.adoptByPrevious(plan)
		return
	}
	if !judgeable(snap, s.now(), plan.Change.Target) {
		return
	}
	if by := replacedBy(plan, snap); by != nil { // 同名删掉重建了：不重发、不进观察，停下等人看
		s.fail(plan.ID, model.PlanExecuting, "", model.PlanCodeTargetReplaced, s.adoptedVerify(plan), by)
		return
	}
	match, known := currentMatches(snap, plan.Change)
	switch {
	case match:
		s.adoptByPrevious(plan)
	case !known:
		s.fail(plan.ID, model.PlanExecuting, "", goneCode(snap, plan.Change), s.adoptedVerify(plan), nil)
	default:
		handedOff = s.adoptNotYetApplied(plan, snap)
	}
}
