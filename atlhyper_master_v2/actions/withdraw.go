package actions

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/command"
)

// 批准之后、指令被 Agent 取走之前还能撤：有人点了撤回；挂的事件恢复或关闭了；自己执行的方案，自动执行被关掉、白名单不再包括它、
// 或同一对象上一次的执行结果变成了待核实。
// 「撤」与「取走」竞争指令历史的同一行（等待中 → 已撤回 / 执行中），只有一个会成；撤掉时方案与指令在同一个事务里改。
// 取走之后撤不掉：照常执行与观察，事件在执行完之前就恢复了的另记一步写明。
// 只管往前执行的那条指令；改回去的指令不在此列（它恢复的是批准时的原值）。

// Withdraw 见 Planner
func (s *PlanService) Withdraw(ctx context.Context, id, actor string) (*model.ActionPlan, error) {
	row, plan, err := s.load(ctx, id)
	if err != nil {
		return nil, err
	}
	if plan.Status != model.PlanExecuting {
		return nil, model.ErrPlanState
	}
	if err := s.withdraw(ctx, row, plan, actor, model.PlanCodeWithdrawn); err != nil {
		return nil, err
	}
	return s.Get(ctx, id)
}

// withdrawReasons 撤回的原因写进指令历史的说明
var withdrawReasons = map[string]string{
	model.PlanCodeWithdrawn:          "批准后有人撤回，Station 还没取走，没有执行",
	model.PlanCodeIncidentRecovered:  "批准后事件已恢复或关闭，Station 还没取走，已撤回，没有执行",
	model.PlanCodeAutoDisabled:       "自动执行已关掉或不再允许这种改动，Station 还没取走，已撤回，没有执行",
	model.PlanCodePreviousUnverified: "同一对象上一次的执行结果变成了待核实，Station 还没取走，已撤回，没有执行",
}

// withdraw 撤掉执行中的方案现在这条指令，方案记已撤回（code 是原因）。
// 已被取走时返回 model.ErrPlanCommandTaken，方案已不在执行中时返回 model.ErrPlanState，都什么都不改
func (s *PlanService) withdraw(ctx context.Context, row *database.ActionPlan, plan *model.ActionPlan, actor, code string) error {
	cmdID, _ := lastIssued(plan)
	now := s.now().UTC()
	next := *row
	next.Status, next.UpdatedAt = model.PlanWithdrawn, now
	outcome, err := s.repo.Withdraw(ctx, &next, model.PlanExecuting,
		database.ActionPlanStep{At: now, Status: model.PlanWithdrawn, Actor: actor, CommandID: cmdID, Code: code}, cmdID, withdrawReasons[code])
	switch {
	case err != nil:
		return fmt.Errorf("撤回方案 %s: %w", row.ID, err)
	case outcome == database.PlanCommandTaken:
		return model.ErrPlanCommandTaken
	case outcome == database.PlanStateMoved:
		return model.ErrPlanState
	}
	s.cmds.WithdrawCommand(cmdID)
	s.recordTimeline(context.WithoutCancel(ctx), &next, now, model.PlanWithdrawn, actor, code)
	log.Info("方案在指令被取走之前撤回", "plan", row.ID, "command", cmdID, "actor", actor, "code", code)
	return nil
}

// withdrawable 现在能不能撤回：执行中、现在这条指令在历史里还是等待中
func (s *PlanService) withdrawable(ctx context.Context, plan *model.ActionPlan) bool {
	if plan.Status != model.PlanExecuting || s.records == nil {
		return false
	}
	cmdID, _ := lastIssued(plan)
	if cmdID == "" {
		return false
	}
	row, err := s.records.GetByCommandID(ctx, cmdID)
	if err != nil {
		log.Warn("查指令有没有被取走失败，不给撤回", "plan", plan.ID, "command", cmdID, "err", err)
		return false
	}
	return row != nil && row.Status == command.StatusPending
}

// mootCode 批准之后下发的理由还在不在：不在时返回撤回的原因，还在为空串。
//   - 挂的事件关闭了，或批准时还要处理、现在进了恢复观察（批准时就已经恢复的是人看过才批准的，不算）；
//   - 自己执行的方案，档位或白名单现在不再允许它不经批准就执行，或同一对象上一次的执行结果待核实。
//
// 查不出来时返回错误
func (s *PlanService) mootCode(ctx context.Context, plan *model.ActionPlan) (string, error) {
	recovered, err := s.recoveredSinceApproval(ctx, plan)
	if err != nil {
		return "", err
	}
	if recovered {
		return model.PlanCodeIncidentRecovered, nil
	}
	if plan.ApprovedBy == actorSystem {
		policy, err := s.policy.PlanPolicy(ctx)
		if err != nil {
			return "", fmt.Errorf("读档位: %w", err)
		}
		if !policy.AutoApproves(plan.Change) {
			return model.PlanCodeAutoDisabled, nil
		}
		if !plan.Change.IsReadOnly() {
			previous, err := s.unverifiedOn(ctx, plan)
			if err != nil {
				return "", err
			}
			if len(previous) > 0 {
				return model.PlanCodePreviousUnverified, nil
			}
		}
	}
	return "", nil
}

// recoveredSinceApproval 挂的事件在批准之后恢复或关闭了没有
func (s *PlanService) recoveredSinceApproval(ctx context.Context, plan *model.ActionPlan) (bool, error) {
	if plan.IncidentID == "" {
		return false, nil
	}
	inc, err := s.incidents.GetByID(ctx, plan.IncidentID)
	if err != nil {
		return false, fmt.Errorf("读方案挂的事件: %w", err)
	}
	if incidentClosed(inc) {
		return true, nil
	}
	approvedAnyway := slices.ContainsFunc(plan.ApprovalGaps, func(g model.PlanNeedGap) bool { return g.Need == model.PlanNeedIncidentOpen })
	return !incidentNeedsHandling(inc) && !approvedAnyway, nil
}

// AllowDelivery 见 agentsdk.DeliveryGate：Agent 来取的那一刻再核对一次。不是方案下发的为 true；改回去的照发；
// 方案已不在执行这条指令（已撤回等）、或下发的理由不在了的撤掉
func (s *PlanService) AllowDelivery(ctx context.Context, cmdID string) (bool, error) {
	row, err := s.repo.PlanByCommand(ctx, cmdID)
	if err != nil {
		return false, fmt.Errorf("按指令找方案: %w", err)
	}
	if row == nil {
		return true, nil
	}
	plan, err := s.withSteps(ctx, row)
	if err != nil {
		return false, err
	}
	if intent, _ := lastRollbackIntent(plan); plan.Status == model.PlanRollingBack && intent == cmdID {
		return true, nil
	}
	if issued, _ := lastIssued(plan); plan.Status != model.PlanExecuting || issued != cmdID {
		return false, nil
	}
	code, err := s.mootCode(ctx, plan)
	if err != nil || code == "" {
		return err == nil, err
	}
	if err := s.withdraw(ctx, row, plan, actorSystem, code); err != nil && !errors.Is(err, model.ErrPlanState) {
		return false, err
	}
	return false, nil
}

// withdrawIfMoot 观察循环每轮：执行中的方案，指令还没被取走而下发的理由不在了 → 撤掉，返回 true。
// 查不出来、已被取走的不动（取走了照常执行；事件先恢复了的由 noteRecoveredAfterTaken 写明）
func (s *PlanService) withdrawIfMoot(ctx context.Context, row *database.ActionPlan) bool {
	plan, err := s.withSteps(ctx, row)
	if err != nil {
		log.Error("读方案失败", "plan", row.ID, "err", err)
		return false
	}
	if !plan.Withdrawable {
		return false
	}
	code, err := s.mootCode(ctx, plan)
	if err != nil {
		log.Warn("核对执行中的方案还该不该下发失败，下一轮再看", "plan", row.ID, "err", err)
		return false
	}
	if code == "" {
		return false
	}
	if err := s.withdraw(ctx, row, plan, actorSystem, code); err != nil {
		log.Info("该撤的方案没有撤掉", "plan", row.ID, "code", code, "err", err)
		return false
	}
	return true
}

// withdrawResend 主控重启后要重新下发之前：上一条指令确定没执行，而下发的理由已经不在 → 记已撤回、不再发，返回 true。
// 查不出来时也不发（这一轮不动，下一轮再看）
func (s *PlanService) withdrawResend(plan *model.ActionPlan, cmdID string) bool {
	ctx, cancel := context.WithTimeout(s.ctx, 10*time.Second)
	defer cancel()
	code, err := s.mootCode(ctx, plan)
	if err != nil {
		log.Warn("重新下发之前核对还该不该下发失败，这一轮不发", "plan", plan.ID, "err", err)
		return true
	}
	if code == "" {
		return false
	}
	s.transition(plan.ID, model.PlanExecuting, model.PlanWithdrawn, actorSystem, cmdID, code)
	return true
}

// noteRecoveredAfterTaken 进入观察时：批准之后、执行完之前事件已经恢复了，另记一步写明（指令当时已被取走，照做）。
// 效果不全是这次改动的；查不出来时不记
func (s *PlanService) noteRecoveredAfterTaken(id string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(s.ctx), 10*time.Second)
	defer cancel()
	plan, err := s.Get(ctx, id)
	if err != nil || plan.Status != model.PlanWatching {
		return
	}
	recovered, err := s.recoveredSinceApproval(ctx, plan)
	if err != nil {
		log.Warn("查事件在执行完之前恢复了没有失败，没有写明", "plan", id, "err", err)
		return
	}
	if recovered {
		s.transition(id, model.PlanWatching, model.PlanWatching, actorSystem, "", model.PlanCodeRecoveredAfterTaken)
	}
}
