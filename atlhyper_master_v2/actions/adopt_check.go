package actions

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"

	"github.com/google/uuid"
)

// 主控重启后接手「执行中」的方案：重发之前先按方案上记的指令号核对上一条指令。
// 指令历史在下发前就写下（见 operations.CommandService.CreateCommand），结果由 Agent 回报写入；
// 重启丢了内存队列的指令会被记成结果未知（可能已经执行）。

// prevOutcome 上一条指令在指令历史里的结果
type prevOutcome int

const (
	prevUnknown   prevOutcome = iota // 查不到、查出错、还在等、结果未知：不知道执行了没有
	prevSucceeded                    // Agent 回报成功
	prevFailed                       // Agent 回报失败，或没能入队：没改
	prevNotTaken                     // 到时限没被 Agent 取走、已撤回：没执行
	// prevNotRecorded 接上了指令历史、查询没出错，但没有这条：写操作的历史在入队前写，写不进就不下发，所以这条没发过
	prevNotRecorded
)

// lastIssued 方案最后一次带指令号进入执行中的那一步：指令号与时刻；没有时为空
func lastIssued(plan *model.ActionPlan) (string, time.Time) {
	for i := len(plan.Steps) - 1; i >= 0; i-- {
		st := plan.Steps[i]
		if st.Status == model.PlanExecuting && st.CommandID != "" {
			at, _ := time.Parse(time.RFC3339, st.At)
			return st.CommandID, at
		}
	}
	return "", time.Time{}
}

// previousOutcome 按指令号查上一条指令的结果；没接上指令历史、没有指令号时为 prevUnknown。
// 回报失败时一并给出这一步该记的说明代码（Agent 写之前核对出对象不是期望的那一个时按核对的结论，其余记指令失败）
func (s *PlanService) previousOutcome(planID, cmdID string) (prevOutcome, string) {
	if s.records == nil || cmdID == "" {
		return prevUnknown, ""
	}
	ctx, cancel := context.WithTimeout(s.ctx, 10*time.Second)
	defer cancel()
	row, err := s.records.GetByCommandID(ctx, cmdID)
	if err != nil {
		log.Warn("接手时查上一条指令的历史失败，按结果不明算", "plan", planID, "command", cmdID, "err", err)
		return prevUnknown, ""
	}
	if row == nil {
		return prevNotRecorded, ""
	}
	switch row.Status {
	case command.StatusSuccess:
		return prevSucceeded, ""
	case command.StatusFailed:
		return prevFailed, storedFailurePlanCode(row.Result)
	case command.StatusTimeout, command.StatusRevoked:
		return prevNotTaken, ""
	}
	return prevUnknown, ""
}

// adoptByPrevious 接手时不重发的两种——重启（不能重复、也没有现值可比）、对象已是方案设的值——按上一条指令的结果定：
// 明确失败 / 没被取走的记失败（那条指令没改过东西，现值正好相符也是别处改的，不当成它做成的，之后也就不会去改回）；
// 成功、结果未知、查不到的进观察，搁置太久的停下等人看（重启的效果记不记在它头上期满时再核对，见 restartConfirmed；其余下结论前比现值）
func (s *PlanService) adoptByPrevious(plan *model.ActionPlan) {
	cmdID, _ := lastIssued(plan)
	switch prev, failCode := s.previousOutcome(plan.ID, cmdID); prev {
	case prevFailed:
		s.transition(plan.ID, model.PlanExecuting, model.PlanFailed, actorSystem, cmdID, failCode)
	case prevNotTaken:
		s.transition(plan.ID, model.PlanExecuting, model.PlanFailed, actorSystem, cmdID, model.PlanCodeNotDelivered)
	default:
		if leftSince(lastIssueAt(plan), s.now()) { // 不从现在起另开一段观察：盯满后没达标又会自动改回
			s.fail(plan.ID, model.PlanExecuting, "", model.PlanCodeLeftTooLong, leftReason(prev), nil)
			return
		}
		if prev == prevSucceeded { // 带上指令号：这一条有执行回执
			s.transition(plan.ID, model.PlanExecuting, model.PlanWatching, actorSystem, cmdID, model.PlanCodeResumed)
			return
		}
		s.transition(plan.ID, model.PlanExecuting, model.PlanWatching, actorSystem, "", model.PlanCodeResumed)
	}
}

// adoptedVerify 接手时停下的方案要不要核实：上一条执行的指令结果不明时要
func (s *PlanService) adoptedVerify(plan *model.ActionPlan) string {
	cmdID, _ := lastIssued(plan)
	prev, _ := s.previousOutcome(plan.ID, cmdID)
	return unknownOutcome(prev, model.PlanVerifyResultUnknown)
}

// adoptNotYetApplied 接手时对象还不是方案设的值（这一轮的数据能用、对象在）：
//   - 上一条已回报成功 → 进观察（之后被改走的由观察按「别处改过」处理）；回报失败 → 记失败；
//   - 对象已归 HPA / 自动纠偏的 Argo CD 管 → 不重发，记 resume_managed；调副本而 HPA 一类这一轮没采到 → 不重发，下一轮再看（见 takeoverOf）；
//   - 现值既不是方案设的值也不是批准时记的原值 → 别处改过，不重发，记 changed_elsewhere；
//   - 上一条确定没执行（没被取走、已撤回）且现值是原值 → 重新下发；搁置太久的不再下发，记没送达；
//   - 上一条结果不明：宽限期（noDataGrace，从上一次下发起）内先不重发、下一轮再核对；过了仍不明 → 记 resume_unverified；
//     记不下原值的方案同样不重发。
//
// 重新下发了返回 true（执行权交给 await）
func (s *PlanService) adoptNotYetApplied(plan *model.ActionPlan, snap *cluster.ClusterSnapshot) bool {
	cmdID, issuedAt := lastIssued(plan)
	prev, failCode := s.previousOutcome(plan.ID, cmdID)
	if prev == prevNotRecorded {
		prev = prevUnknown // 往前执行这一侧按不明处理（宽限期内先不重发）
	}
	left := leftSince(lastIssueAt(plan), s.now())
	switch prev {
	case prevSucceeded:
		if left { // 写成过、现在不是那个值：之后被别处改走了
			s.fail(plan.ID, model.PlanExecuting, "", model.PlanCodeChangedElsewhere, "", nil)
			return false
		}
		s.transition(plan.ID, model.PlanExecuting, model.PlanWatching, actorSystem, cmdID, model.PlanCodeResumed)
		return false
	case prevFailed:
		s.transition(plan.ID, model.PlanExecuting, model.PlanFailed, actorSystem, cmdID, failCode)
		return false
	}
	verify, stopCmd := unknownOutcome(prev, model.PlanVerifyResultUnknown), ""
	if verify == "" {
		stopCmd = cmdID // 知道这一条没执行：停下的那一步带上它
	}
	takenOver := takeoverOf(snap, plan.Change)
	if takenOver.managed() {
		s.fail(plan.ID, model.PlanExecuting, stopCmd, model.PlanCodeResumeManaged, verify, managedBy(snap, plan.Change))
		return false
	}
	original, known := false, false
	if plan.Before != nil {
		original, known = currentMatches(snap, *plan.Before)
	}
	switch {
	case known && !original:
		s.fail(plan.ID, model.PlanExecuting, stopCmd, model.PlanCodeChangedElsewhere, verify, nil)
		return false
	case prev == prevNotTaken && original && left: // 批准过了很久：不再替人补做，什么都没改过
		s.fail(plan.ID, model.PlanExecuting, stopCmd, model.PlanCodeNotDelivered, "", nil)
		return false
	case prev == prevNotTaken && original && takenOver == takeoverUnknown:
		return false // 判不了归不归 HPA 管：不重发，与这一轮数据不能用一样下一轮再看
	case prev == prevNotTaken && original && s.withdrawResend(plan, cmdID):
		return false // 批准之后事件已恢复，或自动执行已关：不再下发
	case prev == prevNotTaken && original:
		log.Info("上一条指令没被取走、对象还是原值，重新下发", "plan", plan.ID, "previous", cmdID)
		return s.relaunch(plan, snap)
	case prev == prevUnknown && original && !issuedAt.IsZero() && s.now().Sub(issuedAt) < noDataGrace:
		return false // 结果可能还会回来（迟到的回报、快照跟上），下一轮再核对
	}
	log.Warn("接手时上一条指令有没有执行查不清，没有重发", "plan", plan.ID, "previous", cmdID)
	s.fail(plan.ID, model.PlanExecuting, stopCmd, model.PlanCodeResumeUnverified, verify, nil)
	return false
}

// lastRollbackIntent 最后一次写成「改回去中」的那一步：记的改回指令号（改版前进的改回去中没有）与时刻
func lastRollbackIntent(plan *model.ActionPlan) (string, time.Time) {
	for i := len(plan.Steps) - 1; i >= 0; i-- {
		if st := plan.Steps[i]; st.Status == model.PlanRollingBack {
			at, _ := time.Parse(time.RFC3339, st.At)
			return st.CommandID, at
		}
	}
	return "", time.Time{}
}

// resumeRollback 接着处理库里的「改回去中」（这一轮数据能用）：返回能不能下发、用哪个指令号（已记进步骤）。
//   - 记下的改回指令已回报成功 → 记已改回（快照可能还没跟上）；回报失败 → 记改回去失败（现值正好是原值也一样：不是它改回的）；
//   - 现值已是原值 → 结果未知、查不到的记已改回；没被取走的没改过东西，原值是别处改回的 → 记失败（别处改过）；
//   - 对象已被删掉重建（identity.go）→ 不重发，记 target_replaced（新对象上的值也不当成已改回）；
//   - 对象已归 HPA / 自动纠偏的 Argo CD 管 → 不重发，记 resume_managed；调副本而 HPA 一类这一轮没采到 → 下一轮再看；对象不在 / 现值不是方案设的值 → 记失败（不覆盖别处的改动）；
//   - 要下发而搁置太久了 → 不发，记 left_too_long、标待核实；
//   - 要下发而原来的事件已结束、同一对象另开了一起 → 不发，记 incident_reopened（见 reopenHold）；
//   - 记下的指令号历史里没有（没发过）→ 用同一个编号下发；没被取走、已撤回 → 先记一步新的指令号再下发；
//   - 结果不明、或改版前进的改回去中没记指令号：宽限期（noDataGrace，从那一步起）内先不重发，过了仍不明记 resume_unverified
func (s *PlanService) resumeRollback(plan *model.ActionPlan, snap *cluster.ClusterSnapshot) (string, bool) {
	cmdID, at := lastRollbackIntent(plan)
	prev, failCode := prevUnknown, ""
	if cmdID != "" {
		prev, failCode = s.previousOutcome(plan.ID, cmdID)
	}
	switch prev {
	case prevSucceeded:
		s.transition(plan.ID, model.PlanRollingBack, model.PlanRolledBack, actorSystem, cmdID, "")
		return "", false
	case prevFailed:
		s.transition(plan.ID, model.PlanRollingBack, rollbackFailedStatus(failCode), actorSystem, cmdID, failCode)
		return "", false
	}
	verify := "" // 改回去的那条发过、结果不明：停下时标待核实
	if prev == prevUnknown {
		verify = model.PlanVerifyRollbackUnknown
	}
	if by := replacedBy(plan, snap); by != nil { // 同名删掉重建了：新对象上的值不能当成改回了，也不下发
		s.fail(plan.ID, model.PlanRollingBack, "", model.PlanCodeTargetReplaced, verify, by)
		return "", false
	}
	if reverted, known := currentMatches(snap, *plan.Before); known && reverted {
		if prev == prevNotTaken {
			s.transition(plan.ID, model.PlanRollingBack, model.PlanFailed, actorSystem, cmdID, model.PlanCodeChangedElsewhere)
			return "", false
		}
		s.transition(plan.ID, model.PlanRollingBack, model.PlanRolledBack, actorSystem, "", "")
		return "", false
	}
	takenOver := takeoverOf(snap, plan.Change)
	if takenOver.managed() {
		s.fail(plan.ID, model.PlanRollingBack, "", model.PlanCodeResumeManaged, verify, managedBy(snap, plan.Change))
		return "", false
	}
	switch match, known := currentMatches(snap, plan.Change); {
	case !known:
		s.fail(plan.ID, model.PlanRollingBack, "", goneCode(snap, plan.Change), verify, nil)
		return "", false
	case !match:
		s.fail(plan.ID, model.PlanRollingBack, "", model.PlanCodeChangedElsewhere, verify, nil)
		return "", false
	}
	if takenOver == takeoverUnknown && (prev == prevNotRecorded || prev == prevNotTaken) {
		return "", false // 判不了归不归 HPA 管：不下发，留在改回去中，下一轮再看
	}
	if prev == prevNotRecorded || prev == prevNotTaken { // 要（重新）下发：再看一次能不能自动改回
		if leftSince(at, s.now()) {
			s.fail(plan.ID, model.PlanRollingBack, "", model.PlanCodeLeftTooLong, model.PlanVerifyLeftTooLong, nil)
			return "", false
		}
		switch held, unknown := s.reopenHold(plan); {
		case held:
			s.transition(plan.ID, model.PlanRollingBack, model.PlanFailed, actorSystem, "", model.PlanCodeIncidentReopened)
			return "", false
		case unknown:
			return "", false
		}
	}
	switch prev {
	case prevNotRecorded:
		return cmdID, true
	case prevNotTaken:
		next := uuid.NewString()
		if !s.transition(plan.ID, model.PlanRollingBack, model.PlanRollingBack, actorSystem, next, "") {
			return "", false
		}
		log.Info("上一条改回的指令没被取走、对象还是方案设的值，重新下发", "plan", plan.ID, "previous", cmdID)
		return next, true
	}
	if !at.IsZero() && s.now().Sub(at) < noDataGrace {
		return "", false // 结果可能还会回来，下一轮再核对
	}
	log.Warn("接着改回去时上一条改回的指令有没有执行查不清，没有重发", "plan", plan.ID, "previous", cmdID)
	s.fail(plan.ID, model.PlanRollingBack, "", model.PlanCodeResumeUnverified, verify, nil)
	return "", false
}
