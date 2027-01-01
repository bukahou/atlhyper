// propose.go 建方案：来自调查结论的与人手动提的，建之前核对对象与改动。

package actions

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/command"
)

// ProposeFromReport 见 Planner
func (s *PlanService) ProposeFromReport(ctx context.Context, clusterID, incidentID string, reportID int64, proposals []model.InvestigationProposal) error {
	return s.proposeAll(ctx, clusterID, incidentID, reportID, proposals, true)
}

// ProposeForApproval 见 Planner
func (s *PlanService) ProposeForApproval(ctx context.Context, clusterID, incidentID string, reportID int64, proposals []model.InvestigationProposal) error {
	return s.proposeAll(ctx, clusterID, incidentID, reportID, proposals, false)
}

// proposeAll 逐条建方案；mayExecute 为假时白名单里的也只留在待批准
func (s *PlanService) proposeAll(ctx context.Context, clusterID, incidentID string, reportID int64, proposals []model.InvestigationProposal, mayExecute bool) error {
	policy, err := s.policy.PlanPolicy(ctx)
	if err != nil {
		return fmt.Errorf("读档位: %w", err)
	}
	if !policy.Propose {
		return nil // 1 档：只调查，建议留在报告里
	}
	auto := 0 // 这份报告已经自己执行了几条
	var built []*model.ActionPlan
	defer func() { s.sayWaiting(ctx, incidentID, built) }()
	for _, p := range proposals {
		if p.Change == nil {
			continue
		}
		if !slices.Contains(model.ReportChangeKinds, p.Change.Kind) {
			log.Warn("分析建议里的改动类型调查不能提，不建方案", "incident", incidentID, "kind", p.Change.Kind)
			continue
		}
		if err := p.Change.Validate(); err != nil {
			log.Warn("分析建议里的改动不合格，不建方案", "incident", incidentID, "title", p.Title, "err", err)
			continue
		}
		plan := &model.ActionPlan{ClusterID: clusterID, IncidentID: s.incidentOf(ctx, clusterID, p.Change.EntityKey(), incidentID),
			Source: model.PlanSourceInvestigation, ReportID: reportID,
			Title: p.Title, Rationale: p.Rationale, Change: *p.Change}
		created, err := s.create(ctx, plan)
		if err != nil {
			// 只跳过这一条（如回到上一次的镜像定不出镜像），同一份报告里别的建议照建
			log.Warn("分析建议没能建成方案，跳过这一条", "incident", incidentID, "title", p.Title, "kind", p.Change.Kind, "target", p.Change.EntityKey(), "err", err)
			continue
		}
		built = append(built, created)
		// 调副本数而对象归 HPA 管：执行了也会被改回，白名单里的也不自动执行（不占这份报告的名额）；
		// 自动执行要的几项没齐、被只拦自动执行的几道拦下（auto_guard.go）的同样不占名额。
		// 白名单里的没有自动执行，一律把原因记进事件时间线（不发通知）
		switch {
		case !policy.AutoApproves(created.Change):
		case !mayExecute:
			s.recordAutoHeld(ctx, created, s.now().UTC(), model.PlanHeldBeforeRecovery, nil)
		case created.HPA != nil:
			s.recordAutoHeld(ctx, created, s.now().UTC(), model.PlanHeldHPAManaged, nil)
		case auto >= policy.MaxAutoPerReport:
			s.recordAutoHeld(ctx, created, s.now().UTC(), model.PlanHeldQuotaUsed, nil)
		default:
			if held := s.autoApprove(ctx, created); !held {
				auto++
			}
		}
	}
	return nil
}

// incidentOf 方案挂哪起事件：改动的对象自己有没关闭的事件（主体就是它；进行中或恢复观察中）时挂那起，有几起取最近开始的（计划内的中断不挂）；
// 没有、或查不到时挂调查所在的那起
func (s *PlanService) incidentOf(ctx context.Context, clusterID, objectKey, investigated string) string {
	if s.routing.Entities == nil {
		return investigated
	}
	rows, err := s.routing.Entities.ListByEntity(ctx, clusterID, []string{objectKey}, time.Time{})
	if err != nil {
		log.Warn("查改动对象自己的事件失败，方案挂在调查所在的事件", "incident", investigated, "object", objectKey, "err", err)
		return investigated
	}
	for _, inc := range rows {
		if inc.Subject == objectKey && !incidentClosed(inc) && !inc.IsExpected() {
			return inc.ID
		}
	}
	return investigated
}

// ProposeChange 按给定的改动建一个待批准的方案（容量页等不来自事件分析的入口）。
// 同一对象上已经有同一来源、还没结束的方案（待批准或执行、观察、改回去中）时返回它，不重复建
func (s *PlanService) ProposeChange(ctx context.Context, clusterID, source string, change model.PlanChange, actor string) (*model.ActionPlan, error) {
	if err := change.Validate(); err != nil {
		return nil, fmt.Errorf("%w：%v", model.ErrPlanInvalid, err)
	}
	if err := s.refuseSidecar(clusterID, change); err != nil {
		return nil, err
	}
	open, err := s.repo.List(ctx, database.ActionPlanQuery{ClusterID: clusterID, Source: source, TargetKey: change.EntityKey(), Statuses: model.PlanOpenStatuses})
	if err != nil {
		return nil, err
	}
	for _, r := range open {
		code, err := s.replaceableCode(ctx, r)
		if err != nil {
			return nil, err
		}
		if code == "" {
			return s.Get(ctx, r.ID)
		}
		if err := s.expire(ctx, r, code); err != nil { // 现在标，另建一个
			return nil, err
		}
	}
	return s.createBy(ctx, &model.ActionPlan{ClusterID: clusterID, Source: source, Change: change}, actor, true)
}

// proposedTargetReplaced 待批准的方案改的对象在最新快照里已删掉重建（与批准时同一个核对，见 identity.go）。
// 读不到快照、方案读不出、对象这一轮不在快照里时判不了，为 false（照旧返回那一份）
func (s *PlanService) proposedTargetReplaced(r *database.ActionPlan) bool {
	snap, err := s.snaps.GetSnapshot(r.ClusterID)
	if err != nil || snap == nil {
		return false
	}
	p, err := fromRow(r)
	if err != nil {
		return false
	}
	return targetReplaced(p, snap)
}

// resolveRollback 回到上一次的镜像：建方案时从快照里的版本历史定下镜像（之后执行、改回去都按这个镜像）
func (s *PlanService) resolveRollback(p *model.ActionPlan) error {
	snap, err := s.snaps.GetSnapshot(p.ClusterID)
	if err != nil {
		return fmt.Errorf("读快照: %w", err)
	}
	img, err := previousImage(snap, p.Change.Target.Namespace, p.Change.Target.Name, p.Change.Container)
	if err != nil {
		return fmt.Errorf("%w：%v", model.ErrPlanInvalid, err)
	}
	if err := (command.UpdateImageParams{Container: p.Change.Container, Image: img}).Validate(); err != nil {
		return fmt.Errorf("%w：历史里的镜像 %q 不合格：%v", model.ErrPlanInvalid, img, err)
	}
	p.Change.Image = img
	return nil
}

func (s *PlanService) create(ctx context.Context, p *model.ActionPlan) (*model.ActionPlan, error) {
	return s.createBy(ctx, p, actorSystem, false)
}

// createBy 建方案，第一步「已生成」记在 actor 名下。once：写入的那一刻同一来源、同一对象已有没结束的方案（别人抢先提了）时用那一份，不另建
func (s *PlanService) createBy(ctx context.Context, p *model.ActionPlan, actor string, once bool) (*model.ActionPlan, error) {
	id, err := newPlanID()
	if err != nil {
		return nil, err
	}
	if err := s.refuseOwnWorkload(p.ClusterID, p.Change); err != nil {
		return nil, err
	}
	if p.Change.Kind == model.ChangeRollbackImage {
		if err := s.resolveRollback(p); err != nil {
			return nil, err
		}
	}
	now := s.now().UTC()
	p.ID, p.Status, p.Reversible = id, model.PlanProposed, p.Change.Reversible()
	if p.Change.IsReadOnly() { // 抓剖析：没有成功条件、不观察
		p.Criteria, p.WatchSeconds, p.WatchFrom = []model.PlanCriterion{}, 0, model.WatchFromExecuted
	} else {
		snap, err := s.snaps.GetSnapshot(p.ClusterID)
		if err != nil {
			snap = nil // 读不到快照：能不能改回按类型、条件只按事件信号推，批准时再按原值定
		}
		if snap != nil {
			p.Reversible, _ = reversibility(snap, p.Change) // 按对象现在的值
			rememberTarget(p, snap)
		}
		if p.Source == model.PlanSourceInvestigation {
			if evidence, ok := s.evidenceOf(ctx, p.ReportID, snap, p.Change); ok {
				p.Evidence = evidence
			}
		}
		if p.Criteria, p.CriteriaNote, err = s.criteriaFor(ctx, p, snap); err != nil {
			return nil, err
		}
		p.WatchSeconds, p.WatchFrom = int(defaultWatch.Seconds()), model.WatchFromOf(p.Criteria)
	}
	row, err := toRow(p, now)
	if err != nil {
		return nil, err
	}
	first := database.ActionPlanStep{At: now, Status: model.PlanProposed, Actor: actor}
	if !once {
		if err := s.repo.Create(ctx, row, first); err != nil {
			return nil, err
		}
		return s.Get(ctx, id)
	}
	existing, err := s.repo.CreateUnlessOpen(ctx, row, first, model.PlanOpenStatuses)
	if err != nil {
		return nil, err
	}
	if existing != "" {
		return s.Get(ctx, existing)
	}
	return s.Get(ctx, id)
}

func newPlanID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("生成方案编号: %w", err)
	}
	return "plan-" + hex.EncodeToString(b), nil
}
