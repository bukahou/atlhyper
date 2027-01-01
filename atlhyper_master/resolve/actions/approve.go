// approve.go 批准一份方案，批准后开始执行。

package actions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/cluster"

	"github.com/google/uuid"
)

// Approve 见 Planner：记原值、迁到执行中（这一步带上指令编号）、同步入队，结果在后台等（受服务的 ctx 约束）。
// 入队失败（集群不在线等）当场记失败、什么都没改；记失败也写不进库时返回 ErrPlanResultPending（方案在库里还是执行中，之后补记）。
// 返回的方案里「执行中」那一步的指令编号供网关记进审计
func (s *PlanService) Approve(ctx context.Context, id string, actor model.PlanActor) (*model.ActionPlan, error) {
	return s.approve(ctx, id, actor, false)
}

// approve 人批准（auto = false）与 3 档自动执行（auto = true）共用：批准前算一次缺哪几项（gapsOf）并随「执行中」一起记下；
// 自动执行另核对授权，缺任何一项时返回 autoHeldError（什么都不改）；再过只拦自动执行的几道（auto_guard.go）
func (s *PlanService) approve(ctx context.Context, id string, actor model.PlanActor, auto bool) (*model.ActionPlan, error) {
	row, plan, err := s.load(ctx, id)
	if err != nil {
		return nil, err
	}
	if plan.Status != model.PlanProposed {
		return nil, model.ErrPlanState
	}
	code, err := s.expiryCode(ctx, row)
	if err != nil {
		return nil, err
	}
	if code != "" {
		if err := s.expire(ctx, row, code); err != nil {
			return nil, err
		}
		return nil, model.ErrPlanExpired
	}
	busy, err := s.repo.CountActive(ctx, row.ClusterID, row.TargetKey, model.PlanInFlight)
	if err != nil {
		return nil, err
	}
	if busy > 0 {
		return nil, model.ErrPlanTargetBusy
	}
	var snap *cluster.ClusterSnapshot
	var snapErr error
	if !plan.Change.IsReadOnly() {
		snap, snapErr = s.snaps.GetSnapshot(row.ClusterID)
	}
	// 先记下核对时事件的样子，再核对缺哪几项：写入批准的那一条同时要求事件仍是这个样子（见 approvalGuard）
	guard, closed, err := s.approvalGuard(ctx, plan, auto)
	if err != nil {
		return nil, err
	}
	if closed {
		if err := s.expire(ctx, row, model.PlanCodeIncidentClosed); err != nil {
			return nil, err
		}
		return nil, model.ErrPlanExpired
	}
	if auto {
		// 不论别的条件齐不齐都不自动做的，先说这一条：缺的几项等一等会齐，这几样不会
		if err := s.autoForbidden(plan.Change, snap); err != nil {
			return nil, err
		}
	}
	gaps := s.gapsOf(ctx, plan, snap, snapErr)
	if auto {
		if gaps = append(gaps, s.authorizedGap(ctx, plan.Change)...); len(gaps) > 0 {
			return nil, &autoHeldError{gaps: gaps}
		}
		if err := s.autoRelated(ctx, plan, snap); err != nil {
			return nil, err
		}
	}
	row.ApprovalGapsJSON = gapsJSON(gaps)
	if plan.Change.IsReadOnly() {
		return heldIfIncidentMoved(auto)(s.startApproved(ctx, row, plan, actor, guard, nil, nil)) // 抓剖析：只读，不记原值
	}
	if snapErr != nil {
		return nil, fmt.Errorf("读快照: %w", snapErr)
	}
	// 与交报告时同一套核对：对象或容器不在时不执行；没有快照、这一类这一轮没采到时核对不了，照旧执行
	switch check := TargetInSnapshot(snap, plan.Change); {
	case check.OwnWorkload:
		return nil, model.ErrPlanOwnWorkload
	case check.Missing():
		return nil, model.ErrPlanTargetMissing
	case check.Skipped != "":
		log.Info("批准时没核对改动的对象与容器", "plan", id, "target", row.TargetKey, "reason", check.Skipped)
	}
	// 同名删掉重建了：现在的不是方案当初看的那一个（与接手、观察、改回去同一个核对）；是同一个时按这一刻的快照重记
	if targetReplaced(plan, snap) {
		return nil, model.ErrPlanTargetReplaced
	}
	rememberTarget(plan, snap)
	row.TargetUID, row.TargetCreatedAt = plan.TargetUID, plan.TargetCreatedAt
	// 与重启后接手、改回去同一处托管核对；HPA 一类没采到（判不了）时人批准照常放行，缺项已记下（自动执行已在 gaps 里拦下）
	switch takeoverOf(snap, plan.Change) {
	case takeoverArgo:
		return nil, model.ErrPlanArgoManaged
	case takeoverHPA:
		return nil, model.ErrPlanHPAManaged
	}
	return heldIfIncidentMoved(auto)(s.startApproved(ctx, row, plan, actor, guard, beforeOf(snap, plan.Change), snap))
}

// startApproved 迁到执行中（这一步带上指令编号）并开始执行：改动的指令同步入队、结果在后台等；抓剖析在后台抓。
// 执行权（markRunning）在「执行中」写进库之前占住：观察循环一看到「执行中」，本进程已登记在处理，不会当成重启前留下的去接手。
// 当场结束的路径在返回前放掉执行权；交给后台的（等结果、抓剖析）由后台做完时放掉
// guard 是写入批准时要同时成立的条件；snap 是批准时核对用的那份快照（下发的指令按它填期望的对象；只读的抓剖析为 nil）
func (s *PlanService) startApproved(ctx context.Context, row *database.ActionPlan, plan *model.ActionPlan, actor model.PlanActor, guard database.ActionPlanGuard, before *model.PlanChange, snap *cluster.ClusterSnapshot) (*model.ActionPlan, error) {
	id := row.ID
	now := s.now().UTC()
	proposed := *row // 来源的调查被取代时按批准前的样子作废（不留批准人、原值）
	proposed.ApprovalGapsJSON = ""
	row.Status, row.ApprovedBy, row.ApprovedAt, row.UpdatedAt = model.PlanExecuting, actor.Name, now, now
	row.Reversible = before != nil
	if before != nil {
		b, err := json.Marshal(before)
		if err != nil {
			return nil, err
		}
		row.BeforeJSON = string(b)
	}
	if !s.markRunning(id) {
		return nil, model.ErrPlanState // 同一方案的另一次批准正在处理
	}
	handedOff := false
	defer func() {
		if !handedOff {
			s.unmarkRunning(id)
		}
	}()
	cmdID := uuid.NewString()
	ok, err := s.repo.TransitionGuarded(ctx, row, model.PlanProposed, database.ActionPlanStep{At: now, Status: model.PlanExecuting, Actor: actor.Name, CommandID: cmdID}, guard)
	if errors.Is(err, database.ErrActionPlanReportSuperseded) {
		if err := s.expire(context.WithoutCancel(ctx), &proposed, model.PlanCodeSuperseded); err != nil {
			return nil, fmt.Errorf("标方案被取代: %w", err)
		}
		log.Info("批准时方案来源的调查已被取代，方案作废", "plan", id, "report", row.ReportID)
		return nil, model.ErrPlanSuperseded
	}
	if errors.Is(err, database.ErrActionPlanIncidentChanged) {
		return nil, s.incidentMoved(context.WithoutCancel(ctx), &proposed)
	}
	if errors.Is(err, database.ErrActionPlanPreviousUnverified) { // 只有自动执行带这一条
		return nil, &autoHeldError{gaps: []model.PlanNeedGap{{Need: model.PlanNeedPreviousVerified}}}
	}
	if errors.Is(err, database.ErrActionPlanTargetBusy) {
		return nil, model.ErrPlanTargetBusy // 与批准前的计数之间被别人抢先批准了同一对象
	}
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, model.ErrPlanState
	}
	s.recordTimeline(context.WithoutCancel(ctx), row, now, model.PlanExecuting, actor.Name, "")
	plan.ApprovedBy = actor.Name
	if plan.Change.IsReadOnly() {
		s.launchCapture(plan, cmdID, actor.UserID)
		handedOff = true
		return s.Get(ctx, id)
	}
	if err := s.issue(context.WithoutCancel(ctx), refFor(plan, snap), plan.Change, cmdID, actor.UserID); err != nil {
		log.Warn("方案的指令没能下发", "plan", id, "err", err)
		if errors.Is(s.settleStep(id, model.PlanExecuting, model.PlanFailed, cmdID, model.PlanCodeNotIssued), errResultPending) {
			// 方案在库里还是执行中：不能当成批准成功返回（页面与审计会以为下发了）
			return nil, fmt.Errorf("%w: %w", model.ErrPlanResultPending, err)
		}
		return s.Get(ctx, id)
	}
	s.await(id, cmdID)
	handedOff = true
	return s.Get(ctx, id)
}
