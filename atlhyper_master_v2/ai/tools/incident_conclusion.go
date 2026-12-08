// 事件的调查结论交给模型 / MCP 客户端：与事件页的调查同一份（GetIncidentInvestigation），给不给按同一个权限（model.InvestigationPermission）
package tools

import (
	"context"
	"math"

	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/model"
)

// conclusionAllowed 调用人能不能读调查结论（与网页的调查接口同一个权限；对话按提问人、MCP 按令牌的等级）
func conclusionAllowed(ctx context.Context) bool {
	return toolkit.FieldAllowed(ctx, toolkit.Access{Permission: model.InvestigationPermission, Sensitivity: toolkit.S0Shape})
}

// readInvestigation 事件最近一次调查（各步按调用人现在的权限裁剪）；读不到为 nil
func readInvestigation(ctx context.Context, d Deps, incidentID string) *model.IncidentInvestigation {
	var allow func(string) bool
	if inv, ok := toolkit.InvocationFrom(ctx); ok {
		allow = inv.Allow
	}
	invest, err := d.Incidents.GetIncidentInvestigation(ctx, incidentID, allow)
	if err != nil {
		return nil
	}
	return invest
}

// conclusionOf 列表里的结论：状态、时间、根因与把握、总结；之后又查了一次没查完的带 lastFailure。还没查、正在查、查失败时只给状态
func conclusionOf(ctx context.Context, d Deps, incidentID string) map[string]any {
	invest := readInvestigation(ctx, d, incidentID)
	if invest == nil {
		return map[string]any{"status": "unavailable"}
	}
	return conclusionSummary(invest)
}

func conclusionSummary(invest *model.IncidentInvestigation) map[string]any {
	out := map[string]any{"status": invest.Status, "at": invest.StartedAt}
	if f := invest.Findings; f.RootCause.Statement != "" {
		out["rootCause"] = f.RootCause.Statement
		out["confidencePct"] = int(math.Round(f.Confidence * 100))
		if f.Summary != "" {
			out["summary"] = f.Summary
		}
	}
	if invest.Status == model.InvestigationFailed && invest.ErrorCode != "" {
		out["errorCode"] = invest.ErrorCode
	}
	if f := invest.LastFailure; f != nil {
		out["lastFailure"] = map[string]any{"errorCode": f.ErrorCode, "at": f.StartedAt, "requestedBy": f.RequestedBy, "note": f.Note}
	}
	return out
}

// fullConclusionOf 详情里的结论：再加证实 / 排除 / 还不确定与做过的各步（第几轮、哪个工具、看的什么；结果摘要不给）
func fullConclusionOf(ctx context.Context, d Deps, incidentID string) map[string]any {
	invest := readInvestigation(ctx, d, incidentID)
	if invest == nil {
		return map[string]any{"status": "unavailable"}
	}
	out := conclusionSummary(invest)
	if _, ok := out["rootCause"]; ok {
		statements := func(points []model.InvestigationPoint) []string {
			s := make([]string, 0, len(points))
			for _, p := range points {
				s = append(s, p.Statement)
			}
			return s
		}
		out["confirmed"], out["ruledOut"], out["open"] = statements(invest.Findings.Confirmed), statements(invest.Findings.RuledOut), statements(invest.Findings.Open)
	}
	steps := make([]map[string]any, 0, len(invest.Steps))
	for _, st := range invest.Steps {
		steps = append(steps, map[string]any{"round": st.Round, "tool": st.Tool, "target": st.Target})
	}
	out["steps"] = steps
	return out
}
