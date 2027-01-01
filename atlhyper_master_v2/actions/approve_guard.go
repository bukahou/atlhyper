package actions

import (
	"context"
	"errors"
	"fmt"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// 核对通过到写入批准之间，方案来源的报告可能刚被取代、挂的事件可能刚关闭、刚恢复或又复发。
// 核对时的样子写进同一条 UPDATE 的条件里（database.ActionPlanGuard）：不成立就不写、不下发，并把原因告诉批准的人。

// approvalGuard 写入批准时要同时成立的条件：
//   - 调查给的方案，来源的报告仍是那起事件最新的深度分析（作废更早方案那一步失败或还没跑到时，旧方案也批不了）；
//   - 挂在事件上的，事件仍是核对时的样子：没关闭、复发次数没变，核对时要处理的仍要处理。预警升级成事件中仍是要处理，不拦；
//     核对时已在恢复观察的照常放行（人批准的规矩，缺的这一项另记下），只要求那一刻还在恢复观察；
//   - 自动执行的，同一对象上一次的执行结果仍不用核实（人批准的不拦，缺的这一项另记下）。
//
// 事件已关闭（或已不在）时 closed = true
func (s *PlanService) approvalGuard(ctx context.Context, p *model.ActionPlan, auto bool) (guard database.ActionPlanGuard, closed bool, err error) {
	if p.Source == model.PlanSourceInvestigation && p.ReportID > 0 {
		guard.ReportRole = aiops.InvestigationRoleAnalysis
	}
	guard.PreviousVerified = auto && !p.Change.IsReadOnly()
	if p.IncidentID == "" {
		return guard, false, nil
	}
	inc, err := s.incidents.GetByID(ctx, p.IncidentID)
	if err != nil {
		return guard, false, fmt.Errorf("读方案挂的事件: %w", err)
	}
	if incidentClosed(inc) {
		return guard, true, nil
	}
	states := []string{inc.State}
	if incidentNeedsHandling(inc) {
		states = []string{string(aiops.StateWarning), string(aiops.StateIncident)}
	}
	guard.Incident = &database.ActionPlanIncident{ID: inc.ID, States: states, Recurrence: inc.Recurrence}
	return guard, false, nil
}

// incidentMoved 写入批准时事件已不是核对时的样子：重读一次，按现在的样子定告诉批准的人什么。
// 关闭了的方案当场作废（与事件关闭作废同一个原因），其余留在待批准
func (s *PlanService) incidentMoved(ctx context.Context, proposed *database.ActionPlan) error {
	inc, err := s.incidents.GetByID(ctx, proposed.IncidentID)
	switch {
	case err != nil:
		log.Warn("批准时事件变了，重读失败，方案留在待批准", "plan", proposed.ID, "incident", proposed.IncidentID, "err", err)
		return model.ErrPlanIncidentChanged
	case incidentClosed(inc):
		if err := s.expire(ctx, proposed, model.PlanCodeIncidentClosed); err != nil {
			return fmt.Errorf("标方案作废: %w", err)
		}
		return model.ErrPlanExpired
	}
	log.Info("批准的那一刻事件的状态刚变，没有执行", "plan", proposed.ID, "incident", inc.ID, "state", inc.State, "recurrence", inc.Recurrence)
	if !incidentNeedsHandling(inc) {
		return model.ErrPlanIncidentRecovered
	}
	return model.ErrPlanIncidentChanged
}

// heldIfIncidentMoved 自动执行时，那一刻事件变了按「事件仍需处理」没齐算：没有自动执行，方案留在待批准，审计与时间线写明缺哪一项
func heldIfIncidentMoved(auto bool) func(*model.ActionPlan, error) (*model.ActionPlan, error) {
	return func(p *model.ActionPlan, err error) (*model.ActionPlan, error) {
		if auto && (errors.Is(err, model.ErrPlanIncidentRecovered) || errors.Is(err, model.ErrPlanIncidentChanged)) {
			return nil, &autoHeldError{gaps: []model.PlanNeedGap{{Need: model.PlanNeedIncidentOpen}}}
		}
		return p, err
	}
}
