// settle.go 把方案推进到下一个状态并写库；写不进去的留着下一轮再写。

package actions

import (
	"context"
	"errors"
	"maps"
	"time"

	"AtlHyper/atlhyper_master/intake/mq"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// settle 按下发结果迁状态：
// 成功 → 观察；停机打断 → 不动（留在执行中，重启后由观察循环按现值接上）；被撤回 → 不动（撤回那一方已写好）；
// 到时限没被取走（已撤回，什么都没改）→ 失败；取走了结果没回来、或 Agent 没法确认写没写上 → 照常观察；其余 → 失败
func (s *PlanService) settle(id, cmdID string, err error) {
	switch {
	case err == nil:
		s.settleStep(id, model.PlanExecuting, model.PlanWatching, cmdID, "")
		s.noteRecoveredAfterTaken(id)
	case s.ctx.Err() != nil:
		log.Info("停机打断了方案执行，重启后接着处理", "plan", id)
	case errors.Is(err, mq.ErrWithdrawn):
		log.Info("方案的指令在被取走之前撤回了", "plan", id) // 撤回时方案已一并改成已撤回（同一个事务）
	case errors.Is(err, mq.ErrNotDelivered):
		log.Warn("方案的指令没被 Station 取走，已撤回", "plan", id)
		s.settleStep(id, model.PlanExecuting, model.PlanFailed, cmdID, model.PlanCodeNotDelivered)
	case errors.Is(err, mq.ErrWaitTimeout), errors.Is(err, errWriteUnverified):
		log.Warn("方案的指令已被取走，结果没回来或 Station 没法确认写没写上，照常观察", "plan", id, "err", err)
		s.settleStep(id, model.PlanExecuting, model.PlanWatching, cmdID, model.PlanCodeResultUnknown)
		s.noteRecoveredAfterTaken(id)
	default:
		log.Warn("方案执行失败", "plan", id, "err", err)
		s.settleStep(id, model.PlanExecuting, model.PlanFailed, cmdID, errPlanCode(err))
	}
}

// errNotIssued 指令没能下发（指令历史写不进、入队失败、集群不在线等）：集群没有改动
var errNotIssued = errors.New("指令没能下发")

// transition 状态 from → to 并追加一步（这一步记现在的时刻）；写成了返回 true。
// 状态已经被别人改过（影响 0 行）或读写出错时什么都没写，返回 false
func (s *PlanService) transition(id, from, to, actor, cmdID, code string) bool {
	ok, _ := s.writeStepNow(id, from, database.ActionPlanStep{At: s.now().UTC(), Status: to, Actor: actor, CommandID: cmdID, Code: code})
	return ok
}

// pendingResult 一个还没写进库的执行结果：从哪个状态出去、写哪一步（指令号与拿到结果的时刻都是原来的）
type pendingResult struct {
	from string
	step database.ActionPlanStep
}

// errResultPending 执行结果写库出错，留在本进程里等观察循环补写
var errResultPending = errors.New("执行结果还没写进库，等补写")

// settleStep 把已经知道的执行结果写成 from → to 的一步（atlhyper 记的）。写库出错时把这一步原样留在本进程里，
// 观察循环每轮先补写，期间不碰这个方案、不重新执行，返回 errResultPending；影响 0 行（状态已被别处改过）时以库里的为准
func (s *PlanService) settleStep(id, from, to, cmdID, code string) error {
	step := database.ActionPlanStep{At: s.now().UTC(), Status: to, Actor: actorSystem, CommandID: cmdID, Code: code}
	if _, err := s.writeStepNow(id, from, step); err != nil {
		s.runningMu.Lock()
		if s.pendingResults == nil {
			s.pendingResults = map[string]pendingResult{}
		}
		s.pendingResults[id] = pendingResult{from: from, step: step}
		s.runningMu.Unlock()
		log.Warn("方案的执行结果没写进库，之后只补写、不重新执行", "plan", id, "to", to, "command", cmdID)
		return errResultPending
	}
	return nil
}

// retryPendingResults 观察循环每轮先补写还没写进库的执行结果：写成了、或方案已被别处改成别的状态（以库里的为准，丢掉）都不再留；
// 仍写不进的留到下一轮
func (s *PlanService) retryPendingResults(ctx context.Context) {
	s.runningMu.Lock()
	pending := maps.Clone(s.pendingResults)
	s.runningMu.Unlock()
	for id, r := range pending {
		if ctx.Err() != nil {
			return
		}
		ok, err := s.writeStep(ctx, id, r.from, r.step)
		if err != nil {
			continue
		}
		if !ok {
			log.Info("补写执行结果之前方案已被改成别的状态，以库里的为准", "plan", id, "to", r.step.Status)
		}
		s.runningMu.Lock()
		delete(s.pendingResults, id)
		s.runningMu.Unlock()
	}
}

func (s *PlanService) writeStepNow(id, from string, step database.ActionPlanStep, also ...func(*database.ActionPlan)) (bool, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(s.ctx), 10*time.Second)
	defer cancel()
	return s.writeStep(ctx, id, from, step, also...)
}

// writeStep 方案仍在 from 时改成 step.Status 并追加这一步（also 另改这一行的别的字段），写成了记时间线、有结果的通知；
// 返回 (true, nil) 写成了，(false, nil) 方案不在了或已不在 from（影响 0 行），(false, err) 读写出错
func (s *PlanService) writeStep(ctx context.Context, id, from string, step database.ActionPlanStep, also ...func(*database.ActionPlan)) (bool, error) {
	row, err := s.repo.Get(ctx, id)
	if err != nil {
		log.Error("读方案失败", "plan", id, "err", err)
		return false, err
	}
	if row == nil || row.Status != from {
		return false, nil
	}
	row.Status, row.UpdatedAt = step.Status, step.At
	if from == model.PlanRollingBack && step.Status == model.PlanRolledBack {
		row.AfterRollback = model.PlanAfterRollbackWatching // 不论从哪条路记成已改回，都接着看服务好没好
	}
	for _, change := range also {
		change(row)
	}
	write := s.repo.Transition
	if !model.PlanIsOpen(step.Status) { // 下结论：判完到写下之间刚到的回执在同一个事务里补上
		write = func(ctx context.Context, p *database.ActionPlan, from string, step database.ActionPlanStep) (bool, error) {
			return s.repo.Conclude(ctx, p, from, step, NoteLateReceipt)
		}
	}
	ok, err := write(ctx, row, from, step)
	if err != nil {
		log.Error("改方案状态失败", "plan", id, "to", step.Status, "err", err)
		return false, err
	}
	if !ok {
		return false, nil
	}
	extra, err := model.ParsePlanStepExtra(step.DetailJSON)
	if err != nil {
		log.Warn("方案这一步的附带内容读不出来", "plan", id, "err", err)
	}
	execution := s.executionAt(ctx, row, step.Status)
	s.recordTimelineWith(ctx, row, step.At, step.Status, "", step.Code, stepFacts{extra: extra, execution: execution})
	if kind, notify := activityKindOf(row, step.Status, step.Code); notify {
		change := changeKindOf(row)
		s.publish(kind, row.IncidentID, step.Actor, aiops.PlanActivity{ID: row.ID, Title: row.Title, Target: row.TargetKey, Code: step.Code, Change: change, TakenOver: extra.TakenOver,
			Execution: execution, Repository: changedRepositoryOf(row)})
	}
	return true, nil
}
