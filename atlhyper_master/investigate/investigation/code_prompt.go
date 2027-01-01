package investigation

import (
	"AtlHyper/atlhyper_master/code/codelocate"
	"AtlHyper/atlhyper_master/investigate/ai/prompts"
	aitools "AtlHyper/atlhyper_master/investigate/ai/tools"
	"AtlHyper/atlhyper_master/investigate/investigation/report"
)

// codeReading 深度分析与复盘的「查代码」一段：工具名与上限从工具、定位到代码与报告的常量取（一处定义）；
// withReport = 报告里有代码位置与修改建议两栏、用交代码两栏的工具交（深度分析）；复盘写进正文
func codeReading(withReport bool) prompts.CodeReading {
	c := prompts.CodeReading{ReadFile: aitools.CodeReadFileToolName, History: aitools.CodeHistoryToolName, ReadCommit: aitools.ReadCommitToolName,
		MaxToolCalls: codelocate.InvestigationCodeTools}
	if withReport {
		c.SubmitTool, c.MaxSuggestionLines = report.CodeFindingsToolName, report.MaxSuggestionLines
	}
	return c
}
