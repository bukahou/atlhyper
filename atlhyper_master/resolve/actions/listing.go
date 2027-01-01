package actions

import (
	"context"
	"fmt"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// 各入口问方案的几种问法：每个入口直接问它要的那一件，⛔ 不从「最近的若干份」里推断有没有。历史展示的条数由调用方给，只管已结束的。

// maxLeftoverPlans 上一起事件留下的方案最多列几份
const maxLeftoverPlans = 10

// ListPlans 见 Planner
func (s *PlanService) ListPlans(ctx context.Context, clusterID, incidentID string, finished int) (*model.PlanListing, error) {
	out, err := s.listing(ctx, database.ActionPlanQuery{ClusterID: clusterID, IncidentID: incidentID}, finished)
	if err != nil {
		return nil, err
	}
	out.Leftover, err = s.leftoverPlans(ctx, clusterID, incidentID)
	return out, err
}

// ListSourcePlans 见 Planner
func (s *PlanService) ListSourcePlans(ctx context.Context, clusterID, source string, finished int) (*model.PlanListing, error) {
	return s.listing(ctx, database.ActionPlanQuery{ClusterID: clusterID, Source: source}, finished)
}

// listing scope 里没结束的全部，与最近结束的 finished 份
func (s *PlanService) listing(ctx context.Context, scope database.ActionPlanQuery, finished int) (*model.PlanListing, error) {
	open, ended := scope, scope
	open.Statuses, ended.NotStatuses, ended.Limit = model.PlanOpenStatuses, model.PlanOpenStatuses, max(finished, 1)
	rows, err := s.repo.List(ctx, open)
	if err != nil {
		return nil, fmt.Errorf("读没结束的方案: %w", err)
	}
	endedRows, err := s.repo.List(ctx, ended)
	if err != nil {
		return nil, fmt.Errorf("读已结束的方案: %w", err)
	}
	total, err := s.repo.Count(ctx, ended)
	if err != nil {
		return nil, fmt.Errorf("数已结束的方案: %w", err)
	}
	out := &model.PlanListing{FinishedOmitted: max(total-len(endedRows), 0), Leftover: []*model.ActionPlan{}}
	out.Plans, err = s.plansOf(ctx, append(rows, endedRows...))
	return out, err
}

// leftoverPlans 同一对象上一起事件留下、没有自动改回的方案（reopenHold 判过、记了 incident_reopened 的）；不按事件查、事件不在时为空
func (s *PlanService) leftoverPlans(ctx context.Context, clusterID, incidentID string) ([]*model.ActionPlan, error) {
	if incidentID == "" {
		return []*model.ActionPlan{}, nil
	}
	inc, err := s.incidents.GetByID(ctx, incidentID)
	if err != nil {
		return nil, fmt.Errorf("读事件 %s: %w", incidentID, err)
	}
	if inc == nil || inc.Subject == "" {
		return []*model.ActionPlan{}, nil
	}
	q := database.ActionPlanLeftoverQuery{ClusterID: clusterID, IncidentID: incidentID, Subject: inc.Subject,
		Code: model.PlanCodeIncidentReopened, Since: inc.StartedAt, Limit: maxLeftoverPlans}
	if inc.ResolvedAt != nil {
		q.Until = *inc.ResolvedAt
	}
	rows, err := s.repo.Leftovers(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("读上一起事件留下的方案: %w", err)
	}
	return s.plansOf(ctx, rows)
}

// ListUnverified 见 Planner
func (s *PlanService) ListUnverified(ctx context.Context, clusterID string) ([]*model.ActionPlan, error) {
	rows, err := s.repo.List(ctx, database.ActionPlanQuery{ClusterID: clusterID, ToVerify: true, NotStatuses: model.PlanOpenStatuses})
	if err != nil {
		return nil, fmt.Errorf("读待核实的方案: %w", err)
	}
	return s.plansOf(ctx, rows)
}

// HasProposed 见 Planner
func (s *PlanService) HasProposed(ctx context.Context, clusterID, incidentID string) (bool, error) {
	n, err := s.repo.Count(ctx, database.ActionPlanQuery{ClusterID: clusterID, IncidentID: incidentID, Statuses: []string{model.PlanProposed}})
	return n > 0, err
}

// OpenByTarget 见 Planner
func (s *PlanService) OpenByTarget(ctx context.Context, clusterID, source string) (map[string]string, error) {
	rows, err := s.repo.List(ctx, database.ActionPlanQuery{ClusterID: clusterID, Source: source, Statuses: model.PlanOpenStatuses})
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, r := range rows {
		if out[r.TargetKey] != "" {
			continue
		}
		code, err := s.replaceableCode(ctx, r)
		if err != nil {
			return nil, err
		}
		if code == "" {
			out[r.TargetKey] = r.ID
		}
	}
	return out, nil
}

func (s *PlanService) plansOf(ctx context.Context, rows []*database.ActionPlan) ([]*model.ActionPlan, error) {
	out := make([]*model.ActionPlan, 0, len(rows))
	for _, r := range rows {
		p, err := s.withSteps(ctx, r)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

// replaceableCode 待批准的方案过了期限还没被观察循环标掉、或改的对象已删掉重建（批准会被拒、留着只会挡住新的）时，标它作废用的代码；
// 照常能用的为空串
func (s *PlanService) replaceableCode(ctx context.Context, r *database.ActionPlan) (string, error) {
	if r.Status != model.PlanProposed {
		return "", nil
	}
	code, err := s.expiryCode(ctx, r)
	if err != nil || code != "" {
		return code, err
	}
	if s.proposedTargetReplaced(r) {
		return model.PlanCodeTargetReplaced, nil
	}
	return "", nil
}
