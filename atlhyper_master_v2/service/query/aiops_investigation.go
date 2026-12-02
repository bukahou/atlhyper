package query

import (
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/enricher"
	"context"
	"encoding/json"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
)

// 步骤摘要的长度上限（详情留在报告里）
const stepSummaryMax = 200

// GetIncidentInvestigation 事件最近一次调查：正在查 / 查完的结论（结构化或旧的文字）/ 失败 / 还没查过
func (q *AIOpsQuery) GetIncidentInvestigation(ctx context.Context, incidentID string) (*model.IncidentInvestigation, error) {
	out := &model.IncidentInvestigation{Status: model.InvestigationNone, Findings: emptyFindings(), Proposals: []model.InvestigationProposal{}, Steps: []model.InvestigationStep{}}
	var latest *database.AIReport
	if q.aiReportRepo != nil {
		reports, err := q.aiReportRepo.ListByIncident(ctx, incidentID)
		if err != nil {
			return nil, fmt.Errorf("读事件 %s 的分析报告: %w", incidentID, err)
		}
		for _, r := range reports { // 新的在前
			if r.Role == "analysis" {
				latest = r
				break
			}
		}
	}
	if q.aiopsAI != nil {
		if job, ok := q.aiopsAI.AnalysisStatus(incidentID); ok {
			switch {
			case job.State == "running":
				out.Status, out.StartedAt = model.InvestigationRunning, job.StartedAt.UTC().Format(time.RFC3339)
				out.Steps = flattenSteps(runningRounds(job))
				return out, nil
			case job.State == "failed" && (latest == nil || job.StartedAt.After(latest.CreatedAt)):
				out.Status, out.ErrorCode, out.StartedAt = model.InvestigationFailed, job.ErrorCode, job.StartedAt.UTC().Format(time.RFC3339)
				return out, nil
			}
		}
	}
	if latest == nil {
		return out, nil
	}
	return investigationOf(latest)
}

func emptyFindings() model.InvestigationFindings {
	return model.InvestigationFindings{Confirmed: []model.InvestigationPoint{}, RuledOut: []model.InvestigationPoint{}, Open: []model.InvestigationPoint{}}
}

// investigationOf 一份分析报告 → 调查结果：交了结构化报告就用它，否则用旧的总结与根因文字、旧的建议
func investigationOf(r *database.AIReport) (*model.IncidentInvestigation, error) {
	out := &model.IncidentInvestigation{
		Status: model.InvestigationDone, ReportID: r.ID, StartedAt: r.CreatedAt.UTC().Format(time.RFC3339), Trigger: r.Trigger,
		DurationMs: r.DurationMs, Findings: emptyFindings(), Proposals: []model.InvestigationProposal{}, Steps: []model.InvestigationStep{},
		Model: r.Model, TokensIn: r.InputTokens, TokensOut: r.OutputTokens,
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
	Tool          string `json:"tool"`
	Params        string `json:"params"`
	ResultSummary string `json:"resultSummary"`
}

// runningRounds 进行中的分析已完成的各轮
func runningRounds(job enricher.AnalysisJob) []stepRound {
	rounds := make([]stepRound, 0, len(job.Steps))
	for _, st := range job.Steps {
		r := stepRound{Round: st.Round}
		for _, c := range st.ToolCalls {
			r.ToolCalls = append(r.ToolCalls, stepCall{Tool: c.Tool, Params: c.Params, ResultSummary: c.ResultSummary})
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
			out = append(out, model.InvestigationStep{Round: r.Round, Tool: c.Tool, Target: stepTarget(c.Params), Summary: string(summary)})
		}
	}
	return out
}

// stepTarget 这一步看的是什么对象（从工具参数里取，写成 命名空间/名字）；参数里没有对象时为空串
func stepTarget(params string) string {
	var p map[string]any
	if json.Unmarshal([]byte(params), &p) != nil {
		return ""
	}
	str := func(k string) string {
		v, _ := p[k].(string)
		return v
	}
	join := func(ns, name string) string {
		if ns == "" || ns == "_cluster" {
			return name
		}
		return ns + "/" + name
	}
	for _, k := range []string{"entity_key", "entity"} {
		if key := str(k); key != "" {
			ns, _, name := aiops.SplitEntityKey(key)
			if name == "" {
				return key
			}
			return join(ns, name)
		}
	}
	for _, k := range []string{"service", "name", "involved_name"} {
		if v := str(k); v != "" {
			return join(str("namespace"), v)
		}
	}
	switch {
	case str("incident_id") != "":
		return str("incident_id")
	case str("trace_id") != "":
		return str("trace_id")
	case str("repo") != "":
		if path := str("path"); path != "" {
			return str("repo") + "/" + path
		}
		return str("repo")
	}
	return ""
}
