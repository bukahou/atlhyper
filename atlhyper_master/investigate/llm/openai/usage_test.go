package openai

import (
	"encoding/json"
	"testing"

	"AtlHyper/atlhyper_master/investigate/llm"
)

func TestUsageInfo_ToUsage(t *testing.T) {
	var u usageInfo
	raw := `{"prompt_tokens":1200,"completion_tokens":300,"prompt_tokens_details":{"cached_tokens":1000},"completion_tokens_details":{"reasoning_tokens":120}}`
	if err := json.Unmarshal([]byte(raw), &u); err != nil {
		t.Fatal(err)
	}
	got := u.toUsage()
	if got.InputTokens != 1200 || got.OutputTokens != 300 || got.CacheReadInputTokens != 1000 || got.ReasoningOutputTokens != 120 {
		t.Errorf("提示数已含缓存、输出已含推理，原样用：%+v", got)
	}
	if got := (&usageInfo{PromptTokens: 5, CompletionTokens: 2}).toUsage(); got.CacheReadInputTokens != 0 || got.InputTokens != 5 {
		t.Errorf("没有明细时：%+v", got)
	}
}

func TestFinishReasonOf(t *testing.T) {
	cases := map[string]llm.FinishReason{
		"stop": llm.FinishStop, "tool_calls": llm.FinishToolCalls, "length": llm.FinishLength, "content_filter": llm.FinishContentFilter, "": "",
	}
	for in, want := range cases {
		if got := finishReasonOf(in); got != want {
			t.Errorf("%q → %q，期望 %q", in, got, want)
		}
	}
}
