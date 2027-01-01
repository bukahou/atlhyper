package incidents

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/investigate/investigation"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// unclearStates 查完了但没查清：一样都没查清的，与只查清了直接原因的
var unclearStates = []string{model.InvestigationStateUnclear, model.InvestigationStatePartial}

// GetIncidentCauses 这几起各查到哪一步、为什么（列表用）：结论一次读完，没有结论的再各一次读完有没有没查完的、自动写的初步看法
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
			if job, known := q.aiopsAI.AnalysisStatus(id); known && job.State == investigation.JobRunning {
				cause = model.IncidentCause{State: model.InvestigationStateRunning}
			}
		}
		out[id] = &cause
	}
	if len(without) == 0 {
		return out, nil
	}
	if q.aiopsEngine != nil {
		failed, err := q.aiopsEngine.IncidentsHavingTimeline(ctx, without, aiops.TimelineInvestigationFailed)
		if err != nil {
			return nil, fmt.Errorf("读几起事件没查完的调查: %w", err)
		}
		for id := range failed {
			if out[id].State == model.InvestigationStateNone {
				out[id].State = model.InvestigationStateFailed
			}
		}
	}
	quick, err := q.quickCauses(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	for _, id := range without {
		if cause, ok := quick[id]; ok && out[id].State == model.InvestigationStateNone {
			out[id] = &cause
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

// withListRules 列表的两种筛选落成查得了的条件（只要哪几起）：没查清的按结论定，反复出现的每个对象的每种事给最近的一起。
// repeats 是反复出现的各写几次（事件编号 → 次数），没按它筛时为 nil
func (q *AIOpsQuery) withListRules(ctx context.Context, opts aiops.IncidentQueryOpts) (_ aiops.IncidentQueryOpts, repeats map[string]aiops.IncidentRepeat, err error) {
	if opts.Repeated {
		if repeats, err = q.repeatedObjects(ctx, opts.ClusterID, opts.Grouped); err != nil {
			return opts, nil, err
		}
		opts.Among = slices.Sorted(maps.Keys(repeats))
		if opts.Among == nil {
			opts.Among = []string{} // 一个都没有：一起都不列，不是不筛
		}
	}
	if !opts.Unclear {
		return opts, repeats, nil
	}
	concluded, err := q.concludedCauses(ctx, opts.ClusterID)
	if err != nil {
		return opts, nil, err
	}
	unclear := []string{}
	for id, cause := range concluded {
		if _, repeated := repeats[id]; slices.Contains(unclearStates, cause.State) && (repeated || !opts.Repeated) {
			unclear = append(unclear, id)
		}
	}
	slices.Sort(unclear)
	opts.Among = unclear
	return opts, repeats, nil
}

// repeatedObjects 反复出现的（规则见 model.IncidentRepeated*）：各取最近的一起与一共几次
func (q *AIOpsQuery) repeatedObjects(ctx context.Context, clusterID string, grouped bool) (map[string]aiops.IncidentRepeat, error) {
	now := time.Now()
	list, err := q.allIncidents(ctx, aiops.IncidentQueryOpts{ClusterID: clusterID, Grouped: grouped, Expected: aiops.ExpectedExclude, Described: true, From: now.AddDate(0, 0, -model.IncidentRepeatedDays)})
	if err != nil {
		return nil, fmt.Errorf("读反复出现的事件: %w", err)
	}
	out := map[string]aiops.IncidentRepeat{}
	for _, r := range aiops.RepeatedOf(list, aiops.RepeatRule{Min: model.IncidentRepeatedMin, Again: model.IncidentRepeatedAgainDays * 24 * time.Hour}, now) {
		out[r.IncidentID] = r.Repeat
	}
	return out, nil
}
