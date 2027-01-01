package ollama

import (
	"encoding/json"
	"testing"

	"AtlHyper/atlhyper_master/investigate/llm"
)

// Ollama 的接口没有 tool_choice：只能调某个工具时只发那一个；不许调时不发工具（这家不回放思考块，换清单不影响历史）
func TestToolsFor_ToolChoice(t *testing.T) {
	tools := []llm.ToolDefinition{{Name: "get_pods", Parameters: json.RawMessage(`{"type":"object"}`)}, {Name: "submit_report", Parameters: json.RawMessage(`{"type":"object"}`)}}
	names := func(list []llm.FunctionTool) []string {
		out := []string{}
		for _, p := range list {
			out = append(out, p.Function.Name)
		}
		return out
	}
	if got := names(toolsFor(&llm.Request{Tools: tools, ToolChoice: llm.RequireTool("submit_report")})); len(got) != 1 || got[0] != "submit_report" {
		t.Errorf("required：%v", got)
	}
	if got := toolsFor(&llm.Request{Tools: tools, ToolChoice: llm.ToolChoice{Mode: llm.ToolChoiceNone}}); len(got) != 0 {
		t.Errorf("none：%v", names(got))
	}
	if got := toolsFor(&llm.Request{Tools: tools}); len(got) != 2 {
		t.Errorf("auto：%v", names(got))
	}
}
