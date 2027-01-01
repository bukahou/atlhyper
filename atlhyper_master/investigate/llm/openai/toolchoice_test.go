package openai

import (
	"encoding/json"
	"testing"

	"AtlHyper/atlhyper_master/investigate/llm"
)

// 一轮的工具要求按 OpenAI 的 tool_choice 写：只能调某个工具 → 按名字指定函数；不许调 → "none"；零值不带
func TestBuildChatRequest_ToolChoice(t *testing.T) {
	tools := []llm.ToolDefinition{{Name: "get_pods", Parameters: json.RawMessage(`{"type":"object"}`)}, {Name: "submit_report", Parameters: json.RawMessage(`{"type":"object"}`)}}
	wire := func(choice llm.ToolChoice) map[string]any {
		raw, err := json.Marshal(buildChatRequest("m", &llm.Request{Messages: []llm.Message{{Role: "user", Content: "q"}}, Tools: tools, ToolChoice: choice}))
		if err != nil {
			t.Fatal(err)
		}
		var out map[string]any
		_ = json.Unmarshal(raw, &out)
		if list, _ := out["tools"].([]any); len(list) != 2 {
			t.Errorf("工具清单变了：%v", out["tools"])
		}
		return out
	}
	got := wire(llm.RequireTool("submit_report"))
	fn, _ := got["tool_choice"].(map[string]any)
	if fn["type"] != "function" || fn["function"].(map[string]any)["name"] != "submit_report" {
		t.Errorf("required：%v", got["tool_choice"])
	}
	if got := wire(llm.ToolChoice{Mode: llm.ToolChoiceNone}); got["tool_choice"] != "none" {
		t.Errorf("none：%v", got["tool_choice"])
	}
	if got := wire(llm.ToolChoice{}); got["tool_choice"] != nil {
		t.Errorf("零值不带：%v", got["tool_choice"])
	}
}
