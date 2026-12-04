package query

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/aiops/enricher"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
)

// 步骤摘要的长度上限（详情留在报告里）
const stepSummaryMax = 200

// GetIncidentInvestigation 事件最近一次调查：正在查 / 查完的结论（结构化或旧的文字）/ 失败 / 还没查过
func (q *AIOpsQuery) GetIncidentInvestigation(ctx context.Context, incidentID string) (*model.IncidentInvestigation, error) {
	out := &model.IncidentInvestigation{Status: model.InvestigationNone, Findings: emptyFindings(), Proposals: []model.InvestigationProposal{}, Steps: []model.InvestigationStep{}}
	var analyses []*database.AIReport // 这起事件的深度分析，新的在前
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
	}
	var latest *database.AIReport
	if len(analyses) > 0 {
		latest = analyses[0]
	}
	if q.aiopsAI != nil {
		if job, ok := q.aiopsAI.AnalysisStatus(incidentID); ok {
			switch {
			case job.State == "running":
				out.Status, out.StartedAt = model.InvestigationRunning, job.StartedAt.UTC().Format(time.RFC3339)
				out.RequestedBy, out.Note = job.RequestedBy, job.Note
				out.Steps = flattenSteps(runningRounds(job))
				return withHistory(out, analyses)
			case job.State == "failed" && (latest == nil || job.StartedAt.After(latest.CreatedAt)):
				out.Status, out.ErrorCode, out.StartedAt = model.InvestigationFailed, job.ErrorCode, job.StartedAt.UTC().Format(time.RFC3339)
				out.RequestedBy, out.Note = job.RequestedBy, job.Note
				out.Steps = flattenSteps(runningRounds(job)) // 失败的那一次只有这份记录：照样给出各步与退回的各处
				out.ReportRejections, out.RejectedParts = job.ReportRejections, slices.Clone(job.RejectedParts)
				return withHistory(out, analyses)
			}
		}
	}
	if latest == nil {
		return withHistory(out, nil)
	}
	shown, err := investigationOf(latest)
	if err != nil {
		return nil, err
	}
	return withHistory(shown, analyses[1:])
}

// withHistory 补上说明的上限与以前的几次深度分析（earlier 新的在前，不含正在显示的那份）
func withHistory(out *model.IncidentInvestigation, earlier []*database.AIReport) (*model.IncidentInvestigation, error) {
	out.NoteMaxLength = enricher.MaxAnalysisNote
	if out.RejectedParts == nil {
		out.RejectedParts = []string{}
	}
	out.History = []model.InvestigationHistoryItem{}
	for _, r := range earlier {
		if len(out.History) == model.InvestigationHistoryMax {
			break
		}
		item := model.InvestigationHistoryItem{ReportID: r.ID, StartedAt: r.CreatedAt.UTC().Format(time.RFC3339), Trigger: r.Trigger,
			RequestedBy: r.RequestedBy, Note: r.Note, RootCause: r.RootCauseAnalysis}
		if r.Findings != "" {
			var f model.InvestigationFindings
			if err := json.Unmarshal([]byte(r.Findings), &f); err != nil {
				return nil, fmt.Errorf("报告 %d 的结论: %w", r.ID, err)
			}
			item.RootCause, item.Confidence, item.Structured = f.RootCause.Statement, f.Confidence, true
		}
		out.History = append(out.History, item)
	}
	return out, nil
}

func emptyFindings() model.InvestigationFindings {
	return model.InvestigationFindings{Confirmed: []model.InvestigationPoint{}, RuledOut: []model.InvestigationPoint{}, Open: []model.InvestigationPoint{}}
}

// investigationOf 一份分析报告 → 调查结果：交了结构化报告就用它，否则用旧的总结与根因文字、旧的建议
func investigationOf(r *database.AIReport) (*model.IncidentInvestigation, error) {
	out := &model.IncidentInvestigation{
		Status: model.InvestigationDone, ReportID: r.ID, StartedAt: r.CreatedAt.UTC().Format(time.RFC3339), Trigger: r.Trigger,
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
	steps, err := investigationSteps(r.InvestigationSteps)
	if err != nil {
		return nil, fmt.Errorf("报告 %d 的调查步骤: %w", r.ID, err)
	}
	out.Steps = steps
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

// investigationSteps 报告里存的调查步骤（每轮几次工具调用）摊平成一步一个工具
func investigationSteps(raw string) ([]model.InvestigationStep, error) {
	out := []model.InvestigationStep{}
	if raw == "" {
		return out, nil
	}
	var rounds []stepRound
	if err := json.Unmarshal([]byte(raw), &rounds); err != nil {
		return nil, err
	}
	return flattenSteps(rounds), nil
}

// stepRound 一轮调查（报告里存的 JSON 与进行中的记录同一形状）
type stepRound struct {
	Round     int        `json:"round"`
	ToolCalls []stepCall `json:"toolCalls"`
}

type stepCall struct {
	Tool          string               `json:"tool"`
	Params        string               `json:"params"`
	ResultSummary string               `json:"resultSummary"`
	Issues        []toolkit.ParamIssue `json:"issues"`
}

// runningRounds 进行中的分析已完成的各轮
func runningRounds(job enricher.AnalysisJob) []stepRound {
	rounds := make([]stepRound, 0, len(job.Steps))
	for _, st := range job.Steps {
		r := stepRound{Round: st.Round}
		for _, c := range st.ToolCalls {
			r.ToolCalls = append(r.ToolCalls, stepCall{Tool: c.Tool, Params: c.Params, ResultSummary: c.ResultSummary, Issues: c.Issues})
		}
		rounds = append(rounds, r)
	}
	return rounds
}

// flattenSteps 每轮几次工具调用摊平成一步一个工具
func flattenSteps(rounds []stepRound) []model.InvestigationStep {
	out := []model.InvestigationStep{}
	for _, r := range rounds {
		for _, c := range r.ToolCalls {
			summary := []rune(c.ResultSummary)
			if len(summary) > stepSummaryMax {
				summary = append(summary[:stepSummaryMax], '…')
			}
			step := model.InvestigationStep{Round: r.Round, Tool: c.Tool, Target: toolkit.CallTarget(c.Params), Summary: string(summary),
				Changes: []model.InvestigationSubmittedChange{}, Rejections: []model.InvestigationRejection{}}
			if c.Tool == enricher.ReportName {
				step.Changes = enricher.SubmittedChanges(c.Params)
			}
			for _, is := range c.Issues {
				step.Rejections = append(step.Rejections, model.InvestigationRejection{Field: is.Field, Category: is.Category, Detail: is.Detail})
			}
			out = append(out, step)
		}
	}
	return out
}
