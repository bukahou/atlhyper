package incidents

import (
	"context"
	"math"

	"AtlHyper/atlhyper_master/detect/errorgroups"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/common/logger"
)

var errorIncidentLog = logger.Module("ErrorIncident")

// ErrorIncident 错误详情里挂着的那起事件：主体、阶段、调查查到哪一步。没有读调查结论的权限时只说有这起事件
// （查到哪一步与把握都不给）；查不到这起事件时为 nil。读不到调查结果时按没权限的样子给，不让整页失败
func (q *AIOpsQuery) ErrorIncident(ctx context.Context, incidentID string, canReadInvestigation bool) *model.ErrorIncidentView {
	if q.aiopsEngine == nil || incidentID == "" {
		return nil
	}
	d, err := q.aiopsEngine.GetIncidentDetail(ctx, incidentID)
	if err != nil {
		errorIncidentLog.Warn("读错误详情里那起事件失败，这一次不显示它", "incident", incidentID, "err", err)
		return nil
	}
	if d == nil {
		return nil
	}
	out := &model.ErrorIncidentView{ID: incidentID, SubjectType: d.SubjectType, SubjectName: d.SubjectName, State: string(d.State), Investigation: model.ErrorInvestigationHidden}
	if !canReadInvestigation {
		return out
	}
	inv, err := q.GetIncidentInvestigation(ctx, incidentID, nil)
	if err != nil {
		errorIncidentLog.Warn("读错误详情里那起事件的调查失败", "incident", incidentID, "err", err)
		return out
	}
	out.Investigation = inv.Status
	if inv.Status == model.InvestigationDone {
		out.ConfidencePct = int(math.Round(inv.Findings.Confidence * 100))
		if c := inv.Findings.Causes; c != nil {
			lead := c.Lead()
			out.CauseKind, out.CausePct = lead.Kind, int(math.Round(lead.Confidence*100))
		}
		out.HasFix = len(inv.Proposals) > 0 || len(inv.Findings.CodeFixes) > 0
	}
	return out
}

var _ errorgroups.IncidentProgress = (*AIOpsQuery)(nil)
