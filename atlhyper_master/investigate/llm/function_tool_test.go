package llm

import (
	"encoding/json"
	"testing"

	"AtlHyper/common/logger"
)

var testLog = logger.Module("LLMTest")

// 发给 OpenAI、Ollama 的工具定义：字段的先后就是这样；参数读不了的按没有参数发，不丢掉这件工具
func TestFunctionTools(t *testing.T) {
	got, err := json.Marshal(FunctionTools(testLog, []ToolDefinition{
		{Name: "query_logs", Description: "查日志", Parameters: json.RawMessage(`{"type":"object","properties":{"service":{"type":"string"}}}`)},
		{Name: "broken", Description: "", Parameters: json.RawMessage(`{`)},
	}))
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"type":"function","function":{"name":"query_logs","description":"查日志","parameters":{"properties":{"service":{"type":"string"}},"type":"object"}}},` +
		`{"type":"function","function":{"name":"broken","description":"","parameters":{"type":"object"}}}]`
	if string(got) != want {
		t.Errorf("%s\n要 %s", got, want)
	}
	if FunctionTools(testLog, nil) != nil {
		t.Error("没有工具时是 nil：请求里不带这一项")
	}
}

// 参数总是一个对象：空的、读不了的、不是对象的都给空对象
func TestToolInput(t *testing.T) {
	for params, want := range map[string]string{
		`{"service":"checkout","limit":5}`: `{"limit":5,"service":"checkout"}`,
		``:                                 `{}`, `{}`: `{}`, `null`: `{}`, `{"service":`: `{}`, `[1]`: `{}`, `"x"`: `{}`,
	} {
		got, err := json.Marshal(ToolInput(testLog, ToolCall{Name: "query_logs", Params: params}))
		if err != nil || string(got) != want {
			t.Errorf("%q → %s（%v），要 %s", params, got, err, want)
		}
	}
}
