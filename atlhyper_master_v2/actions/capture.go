package actions

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/command"

	"github.com/google/uuid"
)

// 抓剖析的方案（只读）：批准后在后台连这个服务一个 Pod 的剖析端口抓一次，结果按剖析的要求者（plan:<方案编号>）挂回方案。
// 状态只走 proposed → executing → succeeded / failed：不查 Argo、不记原值、不观察、不改回。
// Master 重启时还在执行中的重抓一次（只读，可重做）

// captureTimeout 一次抓取最多等多久（剖析服务自己等 Agent 的时限在它里面）
const captureTimeout = 45 * time.Second

// SetProfiles 接上剖析服务（抓剖析的方案用）；没接上时这种方案批准后记「连不上」。只在装配时调用（Start 之前）
func (s *PlanService) SetProfiles(p ProfileCapturer) { s.profiles = p }

// approveCapture 批准抓剖析：迁到执行中（这一步带上指令编号）就返回，抓取在后台做（受服务的 ctx 约束）
func (s *PlanService) approveCapture(ctx context.Context, row *database.ActionPlan, plan *model.ActionPlan, actor model.PlanActor) (*model.ActionPlan, error) {
	now := s.now().UTC()
	row.Status, row.ApprovedBy, row.ApprovedAt, row.UpdatedAt, row.Reversible = model.PlanExecuting, actor.Name, now, now, false
	cmdID := uuid.NewString()
	ok, err := s.repo.Transition(ctx, row, model.PlanProposed, database.ActionPlanStep{At: now, Status: model.PlanExecuting, Actor: actor.Name, CommandID: cmdID})
	if errors.Is(err, database.ErrActionPlanTargetBusy) {
		return nil, model.ErrPlanTargetBusy
	}
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, model.ErrPlanState
	}
	s.recordTimeline(context.WithoutCancel(ctx), row, now, model.PlanExecuting, actor.Name, "")
	plan.ApprovedBy = actor.Name
	s.launchCapture(plan, cmdID, actor.UserID)
	return s.Get(ctx, plan.ID)
}

// launchCapture 在后台抓；抓的期间观察循环不碰这个方案
func (s *PlanService) launchCapture(plan *model.ActionPlan, cmdID string, userID int64) {
	if !s.markRunning(plan.ID) {
		return
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer s.unmarkRunning(plan.ID)
		ctx, cancel := context.WithTimeout(s.ctx, captureTimeout)
		defer cancel()
		code, err := s.capture(ctx, plan, cmdID, userID)
		switch {
		case err == nil:
			s.transition(plan.ID, model.PlanExecuting, model.PlanSucceeded, actorSystem, cmdID, model.PlanCodeProfileCaptured)
		case s.ctx.Err() != nil:
			log.Info("停机打断了抓剖析，重启后重抓", "plan", plan.ID)
		default:
			log.Warn("方案没抓到剖析", "plan", plan.ID, "code", code, "err", err)
			s.transition(plan.ID, model.PlanExecuting, model.PlanFailed, actorSystem, cmdID, code)
		}
	}()
}

// capture 选 Pod 并抓一次；失败时返回步骤的说明代码
func (s *PlanService) capture(ctx context.Context, plan *model.ActionPlan, cmdID string, userID int64) (string, error) {
	if s.profiles == nil {
		return model.PlanCodeProfileUnreached, errors.New("剖析服务没有接上")
	}
	c := plan.Change
	targets, err := s.profiles.Targets(ctx, plan.ClusterID, c.Target.Namespace, c.Service)
	if err != nil {
		return model.PlanCodeProfileUnreached, fmt.Errorf("读能抓的 Pod: %w", err)
	}
	pod := pickCapturePod(targets, c.Pod)
	if pod == "" {
		return model.PlanCodeNoProfileTarget, errors.New("这个服务已经没有能抓的 Pod")
	}
	by := model.ProfileCaptureBy{Requester: profileRequester(plan.ID), UserID: userID, CommandID: cmdID, Issuer: "plan:" + plan.ID}
	if plan.ApprovedBy == actorSystem {
		by.HistorySource = command.SourceAI
	}
	_, err = s.profiles.CaptureFor(ctx, model.ProfileCaptureRequest{ClusterID: plan.ClusterID, Namespace: c.Target.Namespace, Service: c.Service,
		Pod: pod, Kind: c.ProfileKind, Seconds: c.Seconds}, by)
	if errors.Is(err, model.ErrProfileTarget) {
		return model.PlanCodeNoProfileTarget, err
	}
	if err != nil {
		return model.PlanCodeProfileUnreached, err
	}
	return "", nil
}

// pickCapturePod 抓哪个 Pod：建方案时选的那个还能抓且在运行就用它，否则取能抓且在运行的、按名字排第一个；都没有为空串
func pickCapturePod(t *model.ProfileTargets, preferred string) string {
	if t == nil {
		return ""
	}
	ready := func(p model.ProfileTargetPod) bool { return p.Ready }
	if preferred != "" && slices.ContainsFunc(t.Pods, func(p model.ProfileTargetPod) bool { return p.Name == preferred && p.Ready }) {
		return preferred
	}
	if i := slices.IndexFunc(t.Pods, ready); i >= 0 { // Targets 已按名字排好
		return t.Pods[i].Name
	}
	return ""
}

// profileRequester 方案抓的剖析记在谁名下（profiles.requested_by）
func profileRequester(planID string) string { return "plan:" + planID }

// adoptCapture 重启前留在执行中的抓剖析：用新的指令编号重抓一次（记一步「接着做」，不另记批准）
func (s *PlanService) adoptCapture(plan *model.ActionPlan) {
	cmdID := uuid.NewString()
	s.transition(plan.ID, model.PlanExecuting, model.PlanExecuting, actorSystem, cmdID, model.PlanCodeResumed)
	s.launchCapture(plan, cmdID, 0)
}

// captureResult 抓剖析的方案的结果：执行完成的按要求者现查（查不到 = 过了保留期已删）；其余与别的方案为 nil
func (s *PlanService) captureResult(ctx context.Context, p *model.ActionPlan) (*model.PlanProfileResult, error) {
	if p.Change.Kind != model.ChangeCaptureProfile || p.Status != model.PlanSucceeded || s.profiles == nil {
		return nil, nil
	}
	prof, err := s.profiles.ByRequester(ctx, profileRequester(p.ID))
	if err != nil {
		return nil, fmt.Errorf("读方案 %s 抓的剖析: %w", p.ID, err)
	}
	if prof == nil {
		return &model.PlanProfileResult{Expired: true}, nil
	}
	return &model.PlanProfileResult{ProfileID: prof.ID, CapturedAt: prof.CapturedAt, Kind: prof.Kind, Pod: prof.Pod, Note: prof.Note}, nil
}

// planNoticeTitle 通知里方案叫什么：有标题用标题，规则建的（没有标题）写改动的叫法
func planNoticeTitle(row *database.ActionPlan, kind string) string {
	if row.Title != "" {
		return row.Title
	}
	return model.PlanChangeLabel(kind)
}
