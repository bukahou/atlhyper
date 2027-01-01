// 事件的调查结论交给模型 / MCP 客户端：与事件页的调查同一份（GetIncidentInvestigation），给不给按同一个权限（model.InvestigationPermission）
package tools

import (
	"context"
	"math"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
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

// conclusionFieldText 查事件的工具里结论时效几项的说明
const conclusionFieldText = "结论带 evidenceAt（按几点的情况查的）、adviceStatus（对事件现在的样子还适不适用：current 适用；recovered / closed 那之后事件已恢复 / 已关闭；" +
	"earlier_round 那之后又开始了新的一轮，是上一轮的结论，不能当成这一轮的原因）、adviceChangedAt（从什么时候起变的）、outdated（查的时候事件就已变了：recovered 恢复了 / recurred 又开始了新的一轮，没有据此给方案；空串为没变）。" +
	"不是 current 的要写明是几点的情况，不要当成现在的结论。" +
	"rootCause 是原因的一段话，直接原因与根本原因都写在里面；confidencePct 是对根本原因的把握。带 directConfidencePct 的另给对直接原因的把握，" +
	"directCauseClear / rootCauseClear 是各自查清了没有：没查清的照实说还不确定、还差什么，不要把直接原因说成根本原因。没有这几项的是以前的报告，只有这一段话与一个把握。"

// conclusionOf 列表里的结论：状态、时间、原因与把握（分两栏的另说各自查清没有）、总结；之后又查了一次没查完的带 lastFailure。还没查、正在查、查失败时只给状态
func conclusionOf(ctx context.Context, d Deps, incidentID string) map[string]any {
	invest := readInvestigation(ctx, d, incidentID)
	if invest == nil {
		return map[string]any{"status": "unavailable"}
	}
	return conclusionSummary(invest)
}

func conclusionSummary(invest *model.IncidentInvestigation) map[string]any {
	out := map[string]any{"status": invest.Status, "at": invest.StartedAt}
	if invest.Status == model.InvestigationDone {
		// 这份结论按几点的情况查的、对事件现在的样子还适不适用（与事件页同一个判断）
		out["reportId"], out["evidenceAt"], out["adviceStatus"], out["adviceChangedAt"], out["outdated"] =
			invest.ReportID, invest.EvidenceAt, invest.AdviceStatus, invest.AdviceChangedAt, invest.Outdated
	}
	if f := invest.Findings; f.RootCause.Statement != "" {
		out["rootCause"] = f.RootCause.Statement
		out["confidencePct"] = int(math.Round(f.Confidence * 100))
		if c := f.Causes; c != nil {
			// 两样的话已经都在 rootCause 那一段里，这里只补把握与查清没有，不把话再写一遍
			out["directConfidencePct"] = int(math.Round(c.Direct.Confidence * 100))
			out["directCauseClear"], out["rootCauseClear"] = c.Direct.Clear, c.Root.Clear
		}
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
