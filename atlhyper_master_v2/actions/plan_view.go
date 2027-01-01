// plan_view.go 从库里读一份方案，补上各步、对象恢复的情况与当时的事实。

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

// Get 见 Planner
func (s *PlanService) Get(ctx context.Context, id string) (*model.ActionPlan, error) {
	_, plan, err := s.load(ctx, id)
	return plan, err
}

func (s *PlanService) load(ctx context.Context, id string) (*database.ActionPlan, *model.ActionPlan, error) {
	row, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if row == nil {
		return nil, nil, model.ErrPlanNotFound
	}
	p, err := s.withSteps(ctx, row)
	return row, p, err
}

func (s *PlanService) withSteps(ctx context.Context, row *database.ActionPlan) (*model.ActionPlan, error) {
	p, err := fromRow(row)
	if err != nil {
		return nil, err
	}
	if p.Status == model.PlanProposed {
		if deadline := detachedDeadline(row); !deadline.IsZero() {
			p.ExpiresAt = deadline.UTC().Format(time.RFC3339)
		}
		var snap *cluster.ClusterSnapshot
		var snapErr error
		if p.Change.IsReadOnly() {
			p.Reversible, p.IrreversibleReason = false, model.PlanIrreversibleReadOnly
		} else if snap, snapErr = s.snaps.GetSnapshot(p.ClusterID); snapErr == nil {
			if snap != nil {
				p.Impact, p.Argo, p.HPA = impactOf(snap, p.Change), argoOf(snap, p.Change), HPAFor(snap, p.Change)
				p.ManualEdit = model.PlanManualEdit(p.Argo, p.HPA)
				p.RepositoryChange = repositoryChange(beforeOf(snap, p.Change), p.Change)
			}
			// 还没有快照时批准照样执行、记不下原值，与这一类没采到同样说核对不了
			p.Reversible, p.IrreversibleReason = reversibility(snap, p.Change)
		} else if !p.Reversible && !p.Change.Reversible() {
			p.IrreversibleReason = model.PlanIrreversibleRestart
		}
		p.Gaps = s.gapsOf(ctx, p, snap, snapErr)
		if !p.Change.IsReadOnly() {
			if p.PreviousUnverified, err = s.unverifiedOn(ctx, p); err != nil {
				return nil, err
			}
		}
	}
	steps, err := s.repo.Steps(ctx, row.ID)
	if err != nil {
		return nil, err
	}
	if err := fillSteps(p, steps); err != nil {
		return nil, err
	}
	p.FillFacts(s.recoveryFor(ctx, p))
	p.Withdrawable = s.withdrawable(ctx, p)
	p.FillVerification()
	if keepsChange(p) {
		if snap, err := s.snaps.GetSnapshot(p.ClusterID); err == nil {
			match, known := currentMatches(snap, p.Change)
			p.ChangeGone = known && !match
		}
	}
	if p.Result, err = s.captureResult(ctx, p); err != nil {
		return nil, err
	}
	return p, nil
}

// fillSteps 把库里的步骤填进方案
func fillSteps(p *model.ActionPlan, steps []database.ActionPlanStep) error {
	p.Steps = make([]model.PlanStep, len(steps))
	for i, st := range steps {
		p.Steps[i] = model.PlanStep{At: st.At.UTC().Format(time.RFC3339), Status: st.Status, Actor: st.Actor, CommandID: st.CommandID, Code: st.Code}
		unmet, err := model.ParseUnmet(st.UnmetJSON)
		if err != nil {
			return fmt.Errorf("方案 %s 第 %d 步没达标的条件: %w", p.ID, st.Seq, err)
		}
		p.Steps[i].Unmet = unmet
		extra, err := model.ParsePlanStepExtra(st.DetailJSON)
		if err != nil {
			return fmt.Errorf("方案 %s 第 %d 步的附带内容: %w", p.ID, st.Seq, err)
		}
		p.Steps[i].Note, p.Steps[i].TakenOver = extra.Note, extra.TakenOver
		if st.ConfirmedBy != "" {
			p.ConfirmedBy = st.ConfirmedBy // 下结论的那一步（只有一步会记）
		}
	}
	return nil
}

// recoveryFor 方案挂的事件现在恢复了没有；不挂事件、没执行过、读不到时为 nil
func (s *PlanService) recoveryFor(ctx context.Context, p *model.ActionPlan) *aiops.IncidentRecovery {
	if p.IncidentID == "" || p.Status == model.PlanProposed || p.Change.IsReadOnly() {
		return nil
	}
	inc, err := s.incidents.GetByID(ctx, p.IncidentID)
	if err != nil {
		log.Warn("读方案挂的事件失败，说不上恢复与它有没有关系", "plan", p.ID, "incident", p.IncidentID, "err", err)
		return nil
	}
	if inc == nil {
		return nil
	}
	r := aiops.RecoveryOf(aiops.EntityState(inc.State), inc.ResolvedAt != nil, inc.CloseReason, inc.StartedAt, inc.DurationS)
	return &r
}

// executionAt 方案走到 status 这一步时，说的那条指令（已改回、改回失败说的是改回去那条，其余是改动那条）执行没有、凭什么知道的；
// 时间线与通知按它写，⛔ 不把「现值相符」写成「执行完成」。读不到步骤时为空串（不写这一句）
func (s *PlanService) executionAt(ctx context.Context, row *database.ActionPlan, status string) string {
	steps, err := s.repo.Steps(ctx, row.ID)
	if err != nil {
		log.Warn("读方案的步骤失败，时间线与通知不写执行没有", "plan", row.ID, "err", err)
		return ""
	}
	facts, err := FactsOf(row, steps, aiops.IncidentRecovery{})
	if err != nil {
		log.Warn("方案读不出来，时间线与通知不写执行没有", "plan", row.ID, "err", err)
		return ""
	}
	if status == model.PlanRolledBack || status == model.PlanRollbackFailed {
		return facts.Rollback
	}
	return facts.Execution
}

// FactsOf 库里的一份方案的三件事（事件列表判「按方案恢复」用，与方案详情同一个判断）
func FactsOf(row *database.ActionPlan, steps []database.ActionPlanStep, r aiops.IncidentRecovery) (model.PlanFacts, error) {
	p, err := fromRow(row)
	if err != nil {
		return model.PlanFacts{}, err
	}
	if err := fillSteps(p, steps); err != nil {
		return model.PlanFacts{}, err
	}
	p.FillFacts(&r)
	return p.Facts, nil
}

// keepsChange 方案结束时改动留在对象上：达标的，与没达标、因为同一对象另开了一起事件而没有改回的（只读的没有改动）
func keepsChange(p *model.ActionPlan) bool {
	if p.Change.IsReadOnly() {
		return false
	}
	if st := p.ConclusionStep(); p.Status == model.PlanFailed && st != nil {
		return st.Code == model.PlanCodeIncidentReopened
	}
	return p.Status == model.PlanSucceeded
}

// changeKindOf 方案的改动类型（读不出来为空串：只影响通知的叫法）
func changeKindOf(row *database.ActionPlan) string {
	var c struct {
		Kind string `json:"kind"`
	}
	_ = json.Unmarshal([]byte(row.ChangeJSON), &c) // 读不出时为空串：通知照样发，只是不按改动类型写
	return c.Kind
}

// repositoryChange 换镜像时镜像仓库也变了没有（before 是原值）；别的改动、没有原值时为 nil。
// 「回到上一次的镜像」不看：镜像取自对象自己的版本历史
func repositoryChange(before *model.PlanChange, c model.PlanChange) *model.PlanRepositoryChange {
	if before == nil || c.Kind != model.ChangeUpdateImage {
		return nil
	}
	return model.RepositoryChangeOf(before.Image, c.Image)
}

// changedRepositoryOf 执行过的方案换没换镜像仓库（通知用）；没换、不是换镜像、读不出来时为 nil
func changedRepositoryOf(row *database.ActionPlan) *aiops.PlanRepository {
	p, err := fromRow(row)
	if err != nil {
		return nil
	}
	if r := repositoryChange(p.Before, p.Change); r != nil {
		return &aiops.PlanRepository{From: r.From, To: r.To}
	}
	return nil
}
