package query

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"AtlHyper/atlhyper_master_v2/ai/toolbase"
	"AtlHyper/atlhyper_master_v2/ai/toolbase/scrub"
	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/enricher"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/command"
)

// 步骤摘要的长度上限（详情留在报告里）
const stepSummaryMax = 200

// GetIncidentInvestigation 事件最近一次调查：正在查 / 查完的结论（结构化或旧的文字）/ 失败 / 还没查过（自动调查因额度用完没调用时带上哪一项）。
// 各步的结果摘要按看的人现在的权限（allow）与保留期裁剪；allow 为 nil 时一律裁（只读结论的调用方不用步骤）
func (q *AIOpsQuery) GetIncidentInvestigation(ctx context.Context, incidentID string, allow func(permission string) bool) (*model.IncidentInvestigation, error) {
	view := stepView{policy: q.toolView, allow: allow, now: time.Now(), target: q.stepTargets(ctx, incidentID)}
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
		job, ok := q.aiopsAI.AnalysisStatus(incidentID)
		if ok && job.State == enricher.JobRunning {
			out.Status, out.StartedAt = model.InvestigationRunning, job.StartedAt.UTC().Format(time.RFC3339)
			out.RequestedBy, out.Note = job.RequestedBy, job.Note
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
			shown.LastFailure = &model.InvestigationFailure{ErrorCode: failed.ErrorCode, StartedAt: failed.StartedAt.UTC().Format(time.RFC3339),
				RequestedBy: failed.RequestedBy, Note: failed.Note, ReportRejections: failed.ReportRejections, RejectedParts: slices.Clone(failed.RejectedParts)}
			return withHistory(shown, analyses[1:])
		case failed != nil && latest == nil:
			out.Status, out.ErrorCode, out.StartedAt = model.InvestigationFailed, failed.ErrorCode, failed.StartedAt.UTC().Format(time.RFC3339)
			out.RequestedBy, out.Note = failed.RequestedBy, failed.Note
			if ok && job.State == enricher.JobFailed && job.StartedAt.Equal(failed.StartedAt) {
				out.Steps = view.flatten(runningRounds(job), job.StartedAt) // 失败的那一次的各步与退回的各处只在内存里
			}
			out.ReportRejections, out.RejectedParts = failed.ReportRejections, slices.Clone(failed.RejectedParts)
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
	return withHistory(shown, analyses[1:])
}

// failedAfter 没查完的那一次是不是在最新那份结论之后发起的（之前的已被这份结论取代，不再提）。
// 同一起事件同一时刻只有一次深度分析，按开始时刻与报告时刻比
func failedAfter(failed *aiops.InvestigationFailedDetail, latest *database.AIReport) bool {
	return failed.StartedAt.After(latest.CreatedAt)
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
func investigationOf(r *database.AIReport, view stepView) (*model.IncidentInvestigation, error) {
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
	steps, err := investigationSteps(r.InvestigationSteps, r.CreatedAt, view)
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
func investigationSteps(raw string, createdAt time.Time, view stepView) ([]model.InvestigationStep, error) {
	out := []model.InvestigationStep{}
	if raw == "" {
		return out, nil
	}
	var rounds []stepRound
	if err := json.Unmarshal([]byte(raw), &rounds); err != nil {
		return nil, err
	}
	return view.flatten(rounds, createdAt), nil
}

// stepRound 一轮调查（报告里存的 JSON 与进行中的记录同一形状）
type stepRound struct {
	Round     int        `json:"round"`
	ToolCalls []stepCall `json:"toolCalls"`
}

type stepCall struct {
	Tool          string                `json:"tool"`
	Params        string                `json:"params"`
	ResultSummary string                `json:"resultSummary"`
	Issues        []toolkit.ParamIssue  `json:"issues"`
	Access        *toolkit.Access       `json:"access"`
	Label         string                `json:"label"`
	Withheld      *model.AIToolWithheld `json:"withheld"`
	Redactions    []scrub.Count         `json:"redactions"`
	Narrowed      *command.Narrowing    `json:"narrowed"`
}

// runningRounds 进行中的分析已完成的各轮
func runningRounds(job enricher.AnalysisJob) []stepRound {
	rounds := make([]stepRound, 0, len(job.Steps))
	for _, st := range job.Steps {
		r := stepRound{Round: st.Round}
		for _, c := range st.ToolCalls {
			r.ToolCalls = append(r.ToolCalls, stepCall{Tool: c.Tool, Params: c.Params, ResultSummary: c.ResultSummary, Issues: c.Issues,
				Access: c.Access, Label: c.Label, Withheld: c.Withheld, Redactions: c.Redactions, Narrowed: c.Narrowed})
		}
		rounds = append(rounds, r)
	}
	return rounds
}

// stepView 读回调查步骤的规则：与对话消息同一份（ai/toolbase.ViewPolicy），按看的人现在的权限与保留期裁
type stepView struct {
	policy toolbase.ViewPolicy
	allow  toolkit.PermissionCheck
	now    time.Time
	target func(params string) string // nil = toolkit.CallTarget
}

// summaryOf 一步的结果摘要按规则裁剪后的样子（被裁时摘要为空、带原因）。
// 没有 access 的旧记录（迁移前进行中的那一份）按没存处理（失败即关）
func (v stepView) summaryOf(c stepCall, createdAt time.Time) (string, *model.AIToolWithheld) {
	st := toolbase.Stored{Content: c.ResultSummary, Label: c.Label, Withheld: c.Withheld, CreatedAt: createdAt}
	if c.Access != nil {
		st.Access = *c.Access
	} else if st.Withheld == nil {
		st.Withheld = &toolbase.Withheld{Reason: toolbase.WithheldSensitivity, Label: c.Label}
	}
	viewed := v.policy.View(st, v.allow, v.now)
	return viewed.Content, viewed.Withheld
}

// targetOf 一步「看的是什么」：接了名字来源时对象只是错误指纹的换成这种错误的名字
func (v stepView) targetOf(params string) string {
	if v.target != nil {
		return v.target(params)
	}
	return toolkit.CallTarget(params)
}

// stepTargets 调查步骤「看的是什么」：对象只是错误指纹时，在事件所在的集群里换成这种错误的名字（集群第一次用到时才取）
func (q *AIOpsQuery) stepTargets(ctx context.Context, incidentID string) func(params string) string {
	if q.errorNames == nil || q.aiopsEngine == nil {
		return nil
	}
	cluster, looked := "", false
	return func(params string) string {
		return toolkit.CallTargetNamed(params, func(fp string) (string, bool) {
			if !looked {
				looked = true
				if d := q.aiopsEngine.GetIncidentDetail(ctx, incidentID); d != nil {
					cluster = d.ClusterID
				}
			}
			if cluster == "" {
				return "", false
			}
			return q.errorNames.ErrorGroupName(ctx, cluster, fp)
		})
	}
}

// flatten 每轮几次工具调用摊平成一步一个工具
func (v stepView) flatten(rounds []stepRound, createdAt time.Time) []model.InvestigationStep {
	out := []model.InvestigationStep{}
	for _, r := range rounds {
		for _, c := range r.ToolCalls {
			text, withheld := v.summaryOf(c, createdAt)
			summary := []rune(text)
			if len(summary) > stepSummaryMax {
				summary = append(summary[:stepSummaryMax], '…')
			}
			step := model.InvestigationStep{Round: r.Round, Tool: c.Tool, Target: v.targetOf(c.Params), Summary: string(summary), Withheld: withheld,
				Changes: []model.InvestigationSubmittedChange{}, Rejections: []model.InvestigationRejection{}, Redacted: scrub.Total(c.Redactions), Narrowed: c.Narrowed}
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
