package incidents

import (
	"context"
	"encoding/json"
	"fmt"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// aiops_quick_look.go 自动摘要：事件一开就快速看一眼写下的初步看法。没有深入查过的先给它看，深入查过的只看结论

// quickLookOf 这几份报告里最近的一份自动摘要；没有、或是上一轮写的为 nil
func (q *AIOpsQuery) quickLookOf(ctx context.Context, incidentID string, reports []*database.AIReport) (*model.InvestigationQuickLook, error) {
	r := database.LatestReport(reports, aiops.InvestigationRoleBackground, hasQuickLook)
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
	f, err := quickLookFindings(r)
	if err != nil {
		return nil, err
	}
	return model.NewQuickLook(r.AsOf(), f, r.Findings != "", r.RootCauseAnalysis, r.Summary), nil
}

func hasQuickLook(r *database.AIReport) bool {
	return r.Findings != "" || r.Summary != "" || r.RootCauseAnalysis != ""
}

// quickLookFindings 按结构交的那几样；以前存的只有文字，为零值
func quickLookFindings(r *database.AIReport) (f model.QuickLookFindings, err error) {
	if r.Findings == "" {
		return f, nil
	}
	if err := json.Unmarshal([]byte(r.Findings), &f); err != nil {
		return f, fmt.Errorf("报告 %d 的初步看法: %w", r.ID, err)
	}
	return f, nil
}

// quickCauses 一个集群里各起最近一次自动摘要：最可能的那一句，或还看不出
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
		if !hasQuickLook(r) {
			continue
		}
		f, err := quickLookFindings(r)
		if err != nil {
			return nil, err
		}
		out[id] = model.CauseOfQuickLook(f) // 以前存的没有那一句，只写快速看过
	}
	return out, nil
}
