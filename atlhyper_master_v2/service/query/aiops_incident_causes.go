package query

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/enricher"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
)

// unclearStates 查完了但没查清：一样都没查清的，与只查清了直接原因的
var unclearStates = []string{model.InvestigationStateUnclear, model.InvestigationStatePartial}

// GetIncidentCauses 这几起各查到哪一步、为什么（列表用）：结论一次读完，没有结论的再一次读完有没有没查完的
func (q *AIOpsQuery) GetIncidentCauses(ctx context.Context, clusterID string, incidentIDs []string) (map[string]*model.IncidentCause, error) {
	concluded, err := q.concludedCauses(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]*model.IncidentCause, len(incidentIDs))
	var without []string
	for _, id := range incidentIDs {
		cause, ok := concluded[id]
		if !ok {
			cause = model.IncidentCause{State: model.InvestigationStateNone}
			without = append(without, id)
		}
		if q.aiopsAI != nil {
			if job, known := q.aiopsAI.AnalysisStatus(id); known && job.State == enricher.JobRunning {
				cause = model.IncidentCause{State: model.InvestigationStateRunning}
			}
		}
		out[id] = &cause
	}
	if len(without) == 0 || q.aiopsEngine == nil {
		return out, nil
	}
	failed, err := q.aiopsEngine.IncidentsHavingTimeline(ctx, without, aiops.TimelineInvestigationFailed)
	if err != nil {
		return nil, fmt.Errorf("读几起事件没查完的调查: %w", err)
	}
	for id := range failed {
		if out[id].State == model.InvestigationStateNone {
			out[id].State = model.InvestigationStateFailed
		}
	}
	return out, nil
}

// concludedCauses 一个集群里查完了的各起：最近一次结论写成一两句
func (q *AIOpsQuery) concludedCauses(ctx context.Context, clusterID string) (map[string]model.IncidentCause, error) {
	out := map[string]model.IncidentCause{}
	if q.aiReportRepo == nil {
		return out, nil
	}
	reports, err := q.aiReportRepo.LatestFindings(ctx, clusterID)
	if err != nil {
		return nil, fmt.Errorf("读各起事件最近一次的结论: %w", err)
	}
	for id, r := range reports {
		findings, err := findingsOf(r)
		if err != nil {
			return nil, err
		}
		out[id] = model.CauseOf(findings, r.Findings != "")
	}
	return out, nil
}

func findingsOf(r *database.AIReport) (model.InvestigationFindings, error) {
	f := model.InvestigationFindings{RootCause: model.InvestigationRoot{Statement: r.RootCauseAnalysis}}
	if r.Findings == "" {
		return f, nil
	}
	f = model.InvestigationFindings{}
	if err := json.Unmarshal([]byte(r.Findings), &f); err != nil {
		return f, fmt.Errorf("报告 %d 的结论: %w", r.ID, err)
	}
	return f, nil
}

// withListRules 列表的两种筛选落成查得了的条件：没查清的按结论定是哪几起，反复出现的按「多少天里几起」
func (q *AIOpsQuery) withListRules(ctx context.Context, opts aiops.IncidentQueryOpts) (aiops.IncidentQueryOpts, error) {
	if opts.Repeated {
		opts.RepeatedSince, opts.RepeatedMin = time.Now().AddDate(0, 0, -model.IncidentRepeatedDays), model.IncidentRepeatedMin
	}
	if !opts.Unclear {
		return opts, nil
	}
	concluded, err := q.concludedCauses(ctx, opts.ClusterID)
	if err != nil {
		return opts, err
	}
	opts.Among = []string{}
	for id, cause := range concluded {
		if slices.Contains(unclearStates, cause.State) {
			opts.Among = append(opts.Among, id)
		}
	}
	slices.Sort(opts.Among)
	return opts, nil
}
