package investigation

import (
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/ai/prompts"
	aitools "AtlHyper/atlhyper_master/investigate/ai/tools"
	"AtlHyper/atlhyper_master/investigate/investigation/report"
	"AtlHyper/atlhyper_master/shared/model"
)

// 深度分析的系统提示词点名交代码两栏的工具（按清单），同一份清单两次渲染逐字相同；复盘不点名它（两栏写进正文）
func TestAnalysisPrompt_NamesCodeFindingsTool(t *testing.T) {
	offered := func(n string) bool { return n == report.CodeFindingsToolName || n == aitools.CodeReadFileToolName }
	sys := prompts.BuildAnalysisPrompt(ai.MaxToolCallsPerRound, report.ReportName, codeReading(true), offered)
	if sys != prompts.BuildAnalysisPrompt(ai.MaxToolCallsPerRound, report.ReportName, codeReading(true), offered) {
		t.Error("同一份清单两次渲染不同")
	}
	if !strings.Contains(sys, "用 "+report.CodeFindingsToolName+" 交，先交它再交报告") {
		t.Errorf("深度分析没点名交代码两栏的工具：\n%s", sys)
	}
	without := prompts.BuildAnalysisPrompt(ai.MaxToolCallsPerRound, report.ReportName, codeReading(true), func(n string) bool { return n == aitools.CodeReadFileToolName })
	if strings.Contains(without, report.CodeFindingsToolName) {
		t.Error("清单上没有时不点名")
	}
	pm := prompts.BuildPostmortemPrompt(model.MaxPostmortemItems, ai.MaxToolCallsPerRound, report.PostmortemToolName, codeReading(false), offered)
	if strings.Contains(pm, report.CodeFindingsToolName) || !strings.Contains(pm, "写进正文") {
		t.Errorf("复盘不点名交代码两栏的工具：\n%s", pm)
	}
}
