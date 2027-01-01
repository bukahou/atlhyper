package actions

import (
	"context"
	"fmt"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// detachedApprovalWindow 不挂在事件上的方案（容量页、手动建的）从建立起多久没人批准就作废。
// 挂在事件上的随事件关闭作废，不看这个期限
const detachedApprovalWindow = 7 * 24 * time.Hour

// detachedDeadline 不挂在事件上的方案的批准期限；挂在事件上的返回零值
func detachedDeadline(row *database.ActionPlan) time.Time {
	if row.IncidentID != "" {
		return time.Time{}
	}
	return row.CreatedAt.Add(detachedApprovalWindow)
}

// expiryCode 这个待批准的方案现在该不该作废、为什么：挂的事件已关闭（或已不在）→ incident_closed；
// 不挂事件、过了批准期限 → not_approved_in_time；都不是时为空串
func (s *PlanService) expiryCode(ctx context.Context, row *database.ActionPlan) (string, error) {
	if row.IncidentID == "" {
		if !s.now().Before(detachedDeadline(row)) {
			return model.PlanCodeNotApprovedInTime, nil
		}
		return "", nil
	}
	inc, err := s.incidents.GetByID(ctx, row.IncidentID)
	if err != nil {
		return "", fmt.Errorf("读方案挂的事件: %w", err)
	}
	if incidentClosed(inc) {
		return model.PlanCodeIncidentClosed, nil
	}
	return "", nil
}

// incidentClosed 事件已关闭（观察期满或失联关闭）；事件已被保留期删掉也算关闭
func incidentClosed(inc *database.AIOpsIncident) bool {
	return inc == nil || inc.ResolvedAt != nil || inc.State == string(aiops.StateStable)
}

// expire 待批准 → 已过期，记下原因；状态已经变了（被批准或别人先标了）时什么都不做
func (s *PlanService) expire(ctx context.Context, row *database.ActionPlan, code string) error {
	now := s.now().UTC()
	row.Status, row.UpdatedAt = model.PlanExpired, now
	_, err := s.repo.Transition(ctx, row, model.PlanProposed, database.ActionPlanStep{At: now, Status: model.PlanExpired, Actor: actorSystem, Code: code})
	return err
}

// expireStale 观察循环每一轮：把该作废的待批准方案标成已过期（事件已关闭、或不挂事件的过了批准期限）
func (s *PlanService) expireStale(ctx context.Context) {
	rows, err := s.repo.List(ctx, database.ActionPlanQuery{Statuses: []string{model.PlanProposed}})
	if err != nil {
		log.Error("读待批准的方案失败", "err", err)
		return
	}
	for _, row := range rows {
		if ctx.Err() != nil {
			return
		}
		code, err := s.expiryCode(ctx, row)
		if err != nil {
			log.Error("判方案是否作废失败", "plan", row.ID, "err", err)
			continue
		}
		if code == "" {
			continue
		}
		if err := s.expire(ctx, row, code); err != nil {
			log.Error("标方案已过期失败", "plan", row.ID, "err", err)
			continue
		}
		log.Info("待批准的方案作废", "plan", row.ID, "incident", row.IncidentID, "code", code)
	}
}

// SupersedeProposals 见 Planner：这起事件的调查更早（不是 reportID）给的、还待批准的方案标为已过期（superseded）。
// 接上了报告时按报告认（方案按改动的对象挂到了别的事件上也算）；没接上时只认挂在这起事件上的
func (s *PlanService) SupersedeProposals(ctx context.Context, clusterID, incidentID string, reportID int64) error {
	if incidentID == "" {
		return nil
	}
	query := database.ActionPlanQuery{ClusterID: clusterID, IncidentID: incidentID, Source: model.PlanSourceInvestigation, Statuses: []string{model.PlanProposed}}
	if s.routing.Reports != nil {
		reports, err := s.routing.Reports.ListByIncident(ctx, incidentID)
		if err != nil {
			return fmt.Errorf("读事件 %s 的调查报告: %w", incidentID, err)
		}
		// 只取比 reportID 旧的（不在列表里时按编号比）：迟到的旧作废不撤掉更新报告的方案
		current := &database.AIReport{ID: reportID}
		if i := slices.IndexFunc(reports, func(r *database.AIReport) bool { return r.ID == reportID }); i >= 0 {
			current = reports[i]
		}
		for _, r := range reports {
			if current.NewerThan(r) {
				query.ReportIDs = append(query.ReportIDs, r.ID)
			}
		}
		if len(query.ReportIDs) == 0 {
			return nil
		}
		query.IncidentID = ""
	}
	rows, err := s.repo.List(ctx, query)
	if err != nil {
		return fmt.Errorf("读事件 %s 待批准的方案: %w", incidentID, err)
	}
	for _, row := range rows {
		if row.ReportID >= reportID {
			continue
		}
		if err := s.expire(ctx, row, model.PlanCodeSuperseded); err != nil {
			return fmt.Errorf("标方案 %s 被取代: %w", row.ID, err)
		}
		log.Info("待批准的方案被新的调查取代", "plan", row.ID, "incident", incidentID, "report", reportID)
	}
	return nil
}
