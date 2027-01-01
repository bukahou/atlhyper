package tools

import (
	"encoding/json"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
)

// 交给模型与 MCP 客户端的结论：分两栏的说清把握说的是哪一样、各自查清没有，原因只写一遍；
// 以前只有一句的照旧是那一句与一个把握，不多出这几项
func TestConclusionSummary_TwoCauses(t *testing.T) {
	invest := func(f model.InvestigationFindings, structured bool) *model.IncidentInvestigation {
		return &model.IncidentInvestigation{Status: model.InvestigationDone, ReportID: 7, Structured: structured, Findings: f}
	}
	const direct, combined = "查询接口变慢", "直接原因：查询接口变慢。根本原因还不确定。还差：看不到存储自己的指标。"
	got := conclusionSummary(invest(model.InvestigationFindings{Summary: "s", Confidence: 0.4, RootCause: model.InvestigationRoot{Statement: combined},
		Causes: &model.InvestigationCauses{Direct: model.InvestigationCause{Statement: direct, Confidence: 0.9, Clear: true}, Root: model.InvestigationCause{Confidence: 0.4}, Gap: "看不到存储自己的指标"}}, true))
	if got["rootCause"] != combined || got["confidencePct"] != 40 || got["directConfidencePct"] != 90 || got["directCauseClear"] != true || got["rootCauseClear"] != false {
		t.Errorf("分两栏的：%v", got)
	}
	raw, err := json.Marshal(got)
	if err != nil || strings.Count(string(raw), direct) != 1 {
		t.Errorf("原因只写一遍：%s（%v）", raw, err)
	}

	for name, old := range map[string]*model.IncidentInvestigation{
		"以前只有一句的": invest(model.InvestigationFindings{Confidence: 0.8, RootCause: model.InvestigationRoot{Statement: "上限太小"}}, true),
		"旧的文字报告":  invest(model.InvestigationFindings{RootCause: model.InvestigationRoot{Statement: "上限太小"}}, false),
	} {
		got := conclusionSummary(old)
		if got["rootCause"] != "上限太小" || got["confidencePct"] == nil {
			t.Errorf("%s：%v", name, got)
		}
		for _, key := range []string{"directConfidencePct", "directCauseClear", "rootCauseClear"} {
			if _, ok := got[key]; ok {
				t.Errorf("%s不该有 %s：%v", name, key, got)
			}
		}
	}
	// 说明里要讲清这几项（模型只看得到说明）
	for _, word := range []string{"directConfidencePct", "directCauseClear", "rootCauseClear", "confidencePct"} {
		if !strings.Contains(conclusionFieldText, word) {
			t.Errorf("说明里没讲 %s", word)
		}
	}
}
