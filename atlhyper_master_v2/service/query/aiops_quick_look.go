package query

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
)

// aiops_quick_look.go 自动摘要：事件一开就快速看一眼写下的初步看法。没有深入查过的先给它看，深入查过的只看结论

// quickLookOf 这几份报告里最近的一份自动摘要；没有、或是上一轮写的为 nil
func (q *AIOpsQuery) quickLookOf(ctx context.Context, incidentID string, reports []*database.AIReport) (*model.InvestigationQuickLook, error) {
	r := database.LatestReport(reports, aiops.InvestigationRoleBackground, func(r *database.AIReport) bool { return r.Summary != "" || r.RootCauseAnalysis != "" })
	if r == nil {
		return nil, nil
	}
	if q.aiopsEngine != nil {
		d, err := q.aiopsEngine.GetIncidentDetail(ctx, incidentID)
		if err != nil {
			return nil, fmt.Errorf("读事件 %s 这一轮从什么时候开始: %w", incidentID, err)
		}
		if d != nil && d.BeforeRound(r.AsOf()) {
			return nil, nil
		}
	}
	return &model.InvestigationQuickLook{At: r.AsOf().UTC().Format(time.RFC3339), Cause: r.RootCauseAnalysis, Summary: r.Summary}, nil
}

// quickCauses 一个集群里各起最近一次自动摘要写成一句
func (q *AIOpsQuery) quickCauses(ctx context.Context, clusterID string) (map[string]model.IncidentCause, error) {
	out := map[string]model.IncidentCause{}
	if q.aiReportRepo == nil {
		return out, nil
	}
	reports, err := q.aiReportRepo.LatestQuickLooks(ctx, clusterID)
	if err != nil {
		return nil, fmt.Errorf("读各起事件最近一次的摘要: %w", err)
	}
	for id, r := range reports {
		text := r.RootCauseAnalysis
		if text == "" {
			text = r.Summary
		}
		if text != "" {
			out[id] = model.IncidentCause{State: model.InvestigationStateQuick, Statement: model.FirstSentence(text)}
		}
	}
	return out, nil
}
