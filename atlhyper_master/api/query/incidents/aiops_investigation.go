package incidents

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/incident"
	"AtlHyper/atlhyper_master/investigate/investigation"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// GetIncidentInvestigation 事件最近一次调查：正在查 / 查完的结论（结构化或旧的文字）/ 失败 / 还没查过（自动调查因额度用完没调用时带上哪一项）。
// 各步的结果摘要按看的人现在的权限（allow）与保留期裁剪；allow 为 nil 时一律裁（只读结论的调用方不用步骤）
func (q *AIOpsQuery) GetIncidentInvestigation(ctx context.Context, incidentID string, allow func(permission string) bool) (*model.IncidentInvestigation, error) {
	view := stepView{policy: q.ToolView, allow: allow, now: time.Now(), target: q.stepTargets(ctx, incidentID)}
	out := &model.IncidentInvestigation{Status: model.InvestigationNone, Findings: emptyFindings(), Proposals: []model.InvestigationProposal{}, Steps: []model.InvestigationStep{}}
	var analyses []*database.AIReport // 这起事件的深度分析，新的在前
	var quick *model.InvestigationQuickLook
	if q.aiReportRepo != nil {
		reports, err := q.aiReportRepo.ListByIncident(ctx, incidentID)
		if err != nil {
			return nil, fmt.Errorf("读事件 %s 的分析报告: %w", incidentID, err)
		}
		for _, r := range reports {
			if r.Role == "analysis" {
				analyses = append(analyses, r)
			}
		}
		if len(analyses) == 0 {
			if quick, err = q.quickLookOf(ctx, incidentID, reports); err != nil {
				return nil, err
			}
		}
	}
	out.QuickLook = quick // 有结论时不给：下面几处另起一份的都是有结论的
	var latest *database.AIReport
	if len(analyses) > 0 {
		latest = analyses[0]
	}
	if q.aiopsAI != nil {
		job, ok := q.aiopsAI.AnalysisStatus(incidentID)
		if ok && job.State == investigation.JobRunning {
			out.Status, out.StartedAt = model.InvestigationRunning, job.StartedAt.UTC().Format(time.RFC3339)
			out.RequestedBy, out.Note, out.QueuedBehind = job.RequestedBy, job.Note, job.QueuedBehind
			out.Steps = view.flatten(runningRounds(job), job.StartedAt)
			return withHistory(out, analyses)
		}
		// 没查完的那一次从事件时间线读（重启不丢）；只有这一次的各步还在内存里（同一次、没重启时给出）
		failed, err := q.aiopsAI.LatestAnalysisFailure(ctx, incidentID)
		if err != nil {
			return nil, fmt.Errorf("读事件 %s 没查完的调查: %w", incidentID, err)
		}
		switch {
		case failed != nil && latest != nil && failedAfter(failed, latest):
			// 有过结论之后再查没查完：结论仍是上一份，失败另外写明（补充说明随失败给出，不丢）
			shown, err := investigationOf(latest, view)
			if err != nil {
				return nil, err
			}
			if err := q.annotateConclusion(ctx, shown, incidentID, latest.AsOf()); err != nil {
				return nil, err
			}
			shown.LastFailure = &model.InvestigationFailure{ErrorCode: failed.ErrorCode, StartedAt: failed.StartedAt.UTC().Format(time.RFC3339),
				RequestedBy: failed.RequestedBy, Note: failed.Note, ReportRejections: failed.ReportRejections, RejectedParts: slices.Clone(failed.RejectedParts),
				Rejections: view.rejections(failed.Rejections)}
			return withHistory(shown, analyses[1:])
		case failed != nil && latest == nil:
			out.Status, out.ErrorCode, out.StartedAt = model.InvestigationFailed, failed.ErrorCode, failed.StartedAt.UTC().Format(time.RFC3339)
			out.RequestedBy, out.Note = failed.RequestedBy, failed.Note
			if ok && job.State == investigation.JobFailed && job.StartedAt.Equal(failed.StartedAt) {
				out.Steps = view.flatten(runningRounds(job), job.StartedAt) // 失败的那一次的各步与退回的各处只在内存里
			}
			out.ReportRejections, out.RejectedParts = failed.ReportRejections, slices.Clone(failed.RejectedParts)
			out.Rejections, out.RejectedAt = rejectionsBelow(out.Steps, view.rejections(failed.Rejections))
			return withHistory(out, analyses)
		}
	}
	if latest == nil {
		if q.aiopsAI != nil {
			skip, err := q.aiopsAI.LatestBudgetSkip(ctx, incidentID)
			if err != nil {
				return nil, fmt.Errorf("读事件 %s 没有自动调查的原因: %w", incidentID, err)
			}
			if skip != nil {
				out.BudgetSkip = skip.Budget
			}
		}
		return withHistory(out, nil)
	}
	shown, err := investigationOf(latest, view)
	if err != nil {
		return nil, err
	}
	if err := q.annotateConclusion(ctx, shown, incidentID, latest.AsOf()); err != nil {
		return nil, err
	}
	return withHistory(shown, analyses[1:])
}

// annotateConclusion 显示的这份结论（按 at 那时的情况查的，不是写完的时刻）与事件现在的对照：之后又有几起加入这一组、里面的建议现在还适不适用。
// 没接上引擎或事件已不在时组员数为 0、建议按照常（不说不适用）；读失败返回错误，不当成照常
func (q *AIOpsQuery) annotateConclusion(ctx context.Context, shown *model.IncidentInvestigation, incidentID string, at time.Time) error {
	shown.AdviceStatus = model.AdviceCurrent
	if q.aiopsEngine == nil {
		return nil
	}
	d, err := q.aiopsEngine.GetIncidentDetail(ctx, incidentID)
	if err != nil {
		return err
	}
	if d == nil {
		return nil
	}
	own := *d // 补恢复时刻不改引擎给的那一份
	shown.Moments = codeMoments(shown.Findings.CodeOrigin, q.momentsOf(ctx, &own))
	shown.GroupJoinedAfter = groupJoinedAfter(d, incidentID, at)
	status, since := incident.AdviceStatusOf(d.Incident, d.Timeline, at)
	shown.AdviceStatus = status
	if status != model.AdviceCurrent {
		shown.AdviceChangedAt = since.UTC().Format(time.RFC3339)
	}
	return nil
}

// groupJoinedAfter 这一起是一组的代表时，结论（at）之后又开立了几起组员；不在组里、不是代表为 0
func groupJoinedAfter(d *aiops.IncidentDetail, incidentID string, at time.Time) int {
	if d.CoGroup == nil || !d.CoGroup.Representative {
		return 0
	}
	n := 0
	for id, opened := range d.CoGroup.OpenedAt {
		if id != incidentID && opened.After(at) {
			n++
		}
	}
	return n
}

// rejectionsBelow 失败那一次被退回的各处在下面哪里看得到：各步还在（里面有交报告被退回的）就看各步、不另列；
// 各步不在（重启后）就列随没查完那一条存下的；都没有为空
func rejectionsBelow(steps []model.InvestigationStep, stored []aiops.InvestigationRejectedPoint) ([]aiops.InvestigationRejectedPoint, string) {
	for _, st := range steps {
		if len(st.Rejections) > 0 {
			return []aiops.InvestigationRejectedPoint{}, model.RejectedAtSteps
		}
	}
	if len(stored) > 0 {
		return stored, model.RejectedAtList
	}
	return []aiops.InvestigationRejectedPoint{}, model.RejectedAtNone
}

// failedAfter 没查完的那一次是不是在最新那份结论之后发起的（之前的已被这份结论取代，不再提）。
// 同一起事件同一时刻只有一次深度分析，按开始时刻与报告时刻比
func failedAfter(failed *aiops.InvestigationFailedDetail, latest *database.AIReport) bool {
	return failed.StartedAt.After(latest.CreatedAt)
}

// withHistory 补上说明的上限与以前的几次深度分析（earlier 新的在前，不含正在显示的那份）
func withHistory(out *model.IncidentInvestigation, earlier []*database.AIReport) (*model.IncidentInvestigation, error) {
	out.NoteMaxLength = investigation.MaxAnalysisNote
	if out.Moments == nil {
		out.Moments = []aiops.IncidentMoment{}
	}
	if out.RejectedParts == nil {
		out.RejectedParts = []string{}
	}
	if out.Rejections == nil {
		out.Rejections = []aiops.InvestigationRejectedPoint{}
	}
	out.History = []model.InvestigationHistoryItem{}
	for _, r := range earlier {
		if len(out.History) == model.InvestigationHistoryMax {
			break
		}
		item := model.InvestigationHistoryItem{ReportID: r.ID, StartedAt: r.CreatedAt.UTC().Format(time.RFC3339), Trigger: r.Trigger,
			RequestedBy: r.RequestedBy, Note: r.Note, RootCause: r.RootCauseAnalysis, Outdated: r.Outdated}
		if r.Findings != "" {
			var f model.InvestigationFindings
			if err := json.Unmarshal([]byte(r.Findings), &f); err != nil {
				return nil, fmt.Errorf("报告 %d 的结论: %w", r.ID, err)
			}
			item.RootCause, item.Confidence, item.Structured = f.RootCause.Statement, f.Confidence, true
			if f.Causes != nil {
				lead := f.Causes.Lead()
				item.Lead = &lead
			}
		}
		out.History = append(out.History, item)
	}
	return out, nil
}

func emptyFindings() model.InvestigationFindings {
	return model.InvestigationFindings{Confirmed: []model.InvestigationPoint{}, RuledOut: []model.InvestigationPoint{}, Open: []model.InvestigationPoint{}}
}

// investigationOf 一份分析报告 → 调查结果：交了结构化报告就用它，否则用旧的总结与根因文字、旧的建议
func investigationOf(r *database.AIReport, view stepView) (*model.IncidentInvestigation, error) {
	out := &model.IncidentInvestigation{
		Status: model.InvestigationDone, ReportID: r.ID, StartedAt: r.CreatedAt.UTC().Format(time.RFC3339), Trigger: r.Trigger,
		EvidenceAt: r.AsOf().UTC().Format(time.RFC3339), Outdated: r.Outdated,
		DurationMs: r.DurationMs, Findings: emptyFindings(), Proposals: []model.InvestigationProposal{}, Steps: []model.InvestigationStep{},
		Model: r.Model, TokensIn: r.InputTokens, TokensOut: r.OutputTokens, RequestedBy: r.RequestedBy, Note: r.Note,
	}
	if r.Findings != "" {
		if err := json.Unmarshal([]byte(r.Findings), &out.Findings); err != nil {
			return nil, fmt.Errorf("报告 %d 的结论: %w", r.ID, err)
		}
		out.Structured = true
		fillEmpty(&out.Findings)
		if r.Proposals != "" {
			if err := json.Unmarshal([]byte(r.Proposals), &out.Proposals); err != nil {
				return nil, fmt.Errorf("报告 %d 的建议: %w", r.ID, err)
			}
		}
	} else {
		out.Findings.Summary, out.Findings.RootCause.Statement = r.Summary, r.RootCauseAnalysis
		var recs []struct {
			Action string `json:"action"`
			Reason string `json:"reason"`
		}
		if r.Recommendations != "" {
			if err := json.Unmarshal([]byte(r.Recommendations), &recs); err != nil {
				return nil, fmt.Errorf("报告 %d 的旧建议: %w", r.ID, err)
			}
		}
		for _, x := range recs {
			out.Proposals = append(out.Proposals, model.InvestigationProposal{Title: x.Action, Rationale: x.Reason})
		}
	}
	steps, err := investigationSteps(r.InvestigationSteps, r.CreatedAt, view)
	if err != nil {
		return nil, fmt.Errorf("报告 %d 的调查步骤: %w", r.ID, err)
	}
	out.Steps = steps
	out.Conclusion = out.Findings.Conclusion(out.Structured)
	return out, nil
}

func fillEmpty(f *model.InvestigationFindings) {
	if f.Confirmed == nil {
		f.Confirmed = []model.InvestigationPoint{}
	}
	if f.RuledOut == nil {
		f.RuledOut = []model.InvestigationPoint{}
	}
	if f.Open == nil {
		f.Open = []model.InvestigationPoint{}
	}
}
