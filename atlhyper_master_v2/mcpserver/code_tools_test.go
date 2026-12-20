package mcpserver

import (
	"slices"
	"testing"

	aitools "AtlHyper/atlhyper_master_v2/ai/tools"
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
