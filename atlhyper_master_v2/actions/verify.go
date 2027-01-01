package actions

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/cluster"
)

// 没弄清那条指令到底执行没执行就结束的方案标待核实：没达标也不自动改回去（可能根本没改成，现在的值是别人设的），
// 同一个对象不再自动动手，直到有人去集群里看过、写下实际生效了没有。人批准的不拦，批准前看得到。
// 达标而现值正是方案设的值的不用核实（confirmed_by = current_value 写明没有回执）。

// receiptState 改动的那条指令有没有可信的执行回执
type receiptState int

const (
	receiptKnown   receiptState = iota // 有：Agent 回报成功；重启另认下发之后新起的 Pod
	receiptMissing                     // 没有，或同一条指令报了两个相反的结果
	receiptUnread                      // 读指令历史出错：这一轮说不上
)

func (s *PlanService) receiptOf(plan *model.ActionPlan, snap *cluster.ClusterSnapshot) receiptState {
	if plan.NeedsVerification != "" {
		return receiptMissing // 观察中就已标上的：两份回执相反
	}
	got, err := s.hasReceipt(plan)
	switch {
	case got || (plan.Change.Kind == model.ChangeRestart && restartSeen(plan, snap)):
		return receiptKnown
	case err != nil:
		return receiptUnread
	}
	return receiptMissing
}

// needsVerification 写这一步时顺带标待核实；reason 为空串时不标，已经标过的不改原因
func needsVerification(reason string) func(*database.ActionPlan) {
	return func(row *database.ActionPlan) {
		if row.NeedsVerification == "" {
			row.NeedsVerification = reason
		}
	}
}

// fail 记失败（verify 非空时标待核实；by 非 nil 时写明被谁接管了）；写成了返回 true
func (s *PlanService) fail(id, from, cmdID, code, verify string, by *model.PlanTakenOver) bool {
	extra := model.PlanStepExtra{TakenOver: by}
	ok, _ := s.writeStepNow(id, from, database.ActionPlanStep{At: s.now().UTC(), Status: model.PlanFailed, Actor: actorSystem, CommandID: cmdID, Code: code, DetailJSON: extra.JSON()}, needsVerification(verify))
	return ok
}

// unknownOutcome 上一条指令的结果不明（查不到、还在等、结果未知）时该标的原因 reason；知道结果时为空串
func unknownOutcome(prev prevOutcome, reason string) string {
	if prev == prevUnknown || prev == prevNotRecorded {
		return reason
	}
	return ""
}

// unverifiedOn 同一对象上还没核实的方案，新的在前（不算 plan 自己）
func (s *PlanService) unverifiedOn(ctx context.Context, plan *model.ActionPlan) ([]model.PlanUnverified, error) {
	rows, err := s.repo.List(ctx, database.ActionPlanQuery{ClusterID: plan.ClusterID, TargetKey: plan.Change.EntityKey(), ToVerify: true})
	if err != nil {
		return nil, fmt.Errorf("查同一对象上一次核实了没有: %w", err)
	}
	out := []model.PlanUnverified{}
	for _, r := range rows {
		if r.ID != plan.ID {
			out = append(out, model.PlanUnverified{PlanID: r.ID, IncidentID: r.IncidentID, Source: r.Source, EndedAt: r.UpdatedAt.UTC().Format(time.RFC3339), Reason: r.NeedsVerification})
		}
	}
	return out, nil
}

// Verify 见 Planner
func (s *PlanService) Verify(ctx context.Context, id, actor string, req model.PlanVerifyRequest) (*model.ActionPlan, error) {
	code, note, err := req.StepCode()
	if err != nil {
		return nil, err
	}
	row, _, err := s.load(ctx, id)
	if err != nil {
		return nil, err
	}
	if row.NeedsVerification == "" || model.PlanIsOpen(row.Status) {
		return nil, model.ErrPlanNotToVerify
	}
	now := s.now().UTC()
	entry, err := verifiedTimeline(row, actor, code, note, now)
	if err != nil {
		return nil, err
	}
	extra := model.PlanStepExtra{Note: note}
	ok, err := s.repo.Verify(ctx, row, database.ActionPlanStep{At: now, Status: row.Status, Actor: actor, Code: code, DetailJSON: extra.JSON()}, entry)
	if err != nil {
		return nil, fmt.Errorf("记方案 %s 的核实: %w", id, err)
	}
	if !ok {
		return nil, model.ErrPlanNotToVerify // 刚被别人核实过
	}
	log.Info("待核实的方案有人核实了，同一对象放开", "plan", id, "target", row.TargetKey, "reason", row.NeedsVerification, "code", code, "actor", actor)
	return s.Get(ctx, id)
}

// verifiedTimeline 核实记进事件时间线的那一条；不挂在事件上为 nil
func verifiedTimeline(row *database.ActionPlan, actor, code, note string, at time.Time) (*database.AIOpsIncidentTimeline, error) {
	if row.IncidentID == "" {
		return nil, nil
	}
	detail, err := json.Marshal(aiops.PlanStepDetail{PlanID: row.ID, Change: changeKindOf(row), Actor: actor, Code: code, Note: note})
	if err != nil {
		return nil, fmt.Errorf("序列化时间线详情: %w", err)
	}
	return &database.AIOpsIncidentTimeline{IncidentID: row.IncidentID, Timestamp: at, EventType: aiops.TimelinePlanVerified, EntityKey: row.TargetKey, Detail: string(detail)}, nil
}
