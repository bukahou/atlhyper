package mcpserver

import (
	"slices"
	"testing"

	aitools "AtlHyper/atlhyper_master/investigate/ai/tools"
	"AtlHyper/atlhyper_master/investigate/investigation"
)

// 读代码的工具不经 MCP 开放（开放名单里一个也没有）
func TestExposedTools_NoCodeTools(t *testing.T) {
	if len(aitools.CodeToolNames) == 0 {
		t.Fatal("读代码的工具名单是空的")
	}
	for _, name := range aitools.CodeToolNames {
		if slices.Contains(exposedTools, name) {
			t.Errorf("%s 不该经 MCP 开放", name)
		}
	}
	// 阳性对照：开放名单本身读得到
	if !slices.Contains(exposedTools, "query_errors") {
		t.Error("开放名单读错了")
	}
}

// 调查里交报告、交代码两栏的工具只给深度分析（不进注册表），也不经 MCP 开放
func TestExposedTools_NoReportTools(t *testing.T) {
	for _, name := range []string{investigation.ReportName, investigation.CodeFindingsToolName, investigation.PostmortemToolName} {
		if name == "" || slices.Contains(exposedTools, name) {
			t.Errorf("%q 不该经 MCP 开放", name)
		}
	}
}
