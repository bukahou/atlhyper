package actions

import (
	"context"
	"errors"
	"slices"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/command"
)

// heldCodes 批准被拦下的错误 → 时间线上写的原因；没列的（读写出错）记 error
var heldCodes = []struct {
	err  error
	code string
}{
	{model.ErrPlanTargetBusy, model.PlanHeldTargetBusy},
	{model.ErrPlanArgoManaged, model.PlanHeldArgoManaged},
	{model.ErrPlanHPAManaged, model.PlanHeldHPAManaged},
	{model.ErrPlanTargetMissing, model.PlanHeldTargetMissing},
	{model.ErrPlanTargetReplaced, model.PlanHeldTargetReplaced},
	{model.ErrPlanSuperseded, model.PlanHeldSuperseded},
	{model.ErrPlanExpired, model.PlanHeldExpired},
	{model.ErrPlanState, model.PlanHeldMoved},
	{model.ErrPlanSystemNamespace, model.PlanHeldSystemNamespace},
	{model.ErrPlanOwnWorkload, model.PlanHeldSystemNamespace},
	{model.ErrPlanScaleToZero, model.PlanHeldScaleToZero},
	{model.ErrPlanUnrelated, model.PlanHeldUnrelated},
}

func heldCodeOf(err error) string {
	for _, h := range heldCodes {
		if errors.Is(err, h.err) {
			return h.code
		}
	}
	return model.PlanHeldError
}

// autoApprove 3 档白名单里的方案：以 atlhyper 的名义批准并执行，写一条来源为 ai 的审计；
// 同一对象正忙等批准失败时方案留在待批准，审计照写失败，原因记进事件时间线。
// 执行那一刻自动执行要的几项（gapsOf + 授权）缺任何一项时不执行、方案留在待批准，审计与事件时间线记下缺的几项，返回 held = true；
// 被只拦自动执行的几道拦下（auto_guard.go）时同样返回 held = true，审计与时间线记的是哪一道
func (s *PlanService) autoApprove(ctx context.Context, plan *model.ActionPlan) (held bool) {
	start := s.now().UTC()
	approved, err := s.approve(ctx, plan.ID, model.PlanActor{Name: actorSystem}, true)
	entry := &database.AuditLog{
		Timestamp: start, Username: actorSystem, Source: command.SourceAI, Action: "execute", Resource: "action_plan",
		Path: "/api/v2/plans/" + plan.ID, StatusCode: 200, Success: err == nil,
	}
	if gaps := heldGaps(err); gaps != nil {
		log.Info("白名单里的方案没有自动执行：要的几项没齐，留在待批准", "plan", plan.ID, "gaps", gapsJSON(gaps))
		entry.StatusCode, entry.PlanGapsJSON = 409, gapsJSON(gaps) // 缺哪几项已经写在 PlanGapsJSON
		s.recordAutoHeld(context.WithoutCancel(ctx), plan, start, "", gaps)
		if aerr := s.audit.Create(context.WithoutCancel(ctx), entry); aerr != nil {
			log.Error("写没有自动执行的审计失败", "plan", plan.ID, "err", aerr)
		}
		return true
	}
	if err == nil {
		entry.PlanGapsJSON = gapsJSON(approved.ApprovalGaps)
		s.publish(aiops.ActivityPlanAuto, approved.IncidentID, actorSystem,
			aiops.PlanActivity{ID: approved.ID, Title: approved.Title, Target: approved.Change.EntityKey(), Change: approved.Change.Kind})
		entry.CommandID = executingCommand(approved) // 与人批准时网关记的一样：审计带上下发的指令
		if approved.NotIssued() {
			// 指令没能下发：指令历史里没有这条指令，与网关一样记失败、不带指令号
			entry.Success, entry.CommandID = false, ""
		}
	}
	switch {
	case errors.Is(err, model.ErrPlanResultPending):
		log.Warn("白名单里的方案没能下发，记失败暂时写不进库，之后补记", "plan", plan.ID, "err", err)
		entry.StatusCode, entry.ErrorMessage = 503, model.PlanHeldResultPending
	case err != nil:
		s.recordAutoHeld(context.WithoutCancel(ctx), plan, start, heldCodeOf(err), nil)
		log.Warn("白名单里的方案没能自己执行，留在待批准", "plan", plan.ID, "err", err)
		entry.StatusCode, entry.ErrorMessage = 409, heldCodeOf(err) // 页面按代码写成话；原文在上面那条日志里
		held = heldByAutoGuard(err)
		if !held && !isApproveConflict(err) {
			entry.StatusCode = 500
		}
	}
	if aerr := s.audit.Create(context.WithoutCancel(ctx), entry); aerr != nil {
		log.Error("写自己执行的审计失败", "plan", plan.ID, "err", aerr)
	}
	return held
}

// approveConflicts 批准被拦下、没有执行的几种原因（网关回 409；自己执行时审计记 409，不当成执行失败）。
// 来源的调查被取代时方案作废，别的留在待批准
var approveConflicts = []error{model.ErrPlanTargetBusy, model.ErrPlanState, model.ErrPlanArgoManaged, model.ErrPlanHPAManaged, model.ErrPlanTargetMissing,
	model.ErrPlanOwnWorkload, model.ErrPlanTargetReplaced, model.ErrPlanSuperseded, model.ErrPlanExpired, model.ErrPlanIncidentRecovered, model.ErrPlanIncidentChanged}

func isApproveConflict(err error) bool {
	return slices.ContainsFunc(approveConflicts, func(target error) bool { return errors.Is(err, target) })
}
