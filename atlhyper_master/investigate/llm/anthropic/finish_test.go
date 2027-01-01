package anthropic

import (
	"testing"

	"AtlHyper/atlhyper_master/investigate/llm"

	anthropicsdk "github.com/anthropics/anthropic-sdk-go/v2"
)

func TestFinishReasonOf(t *testing.T) {
	cases := map[anthropicsdk.StopReason]llm.FinishReason{
		anthropicsdk.StopReasonEndTurn:   llm.FinishStop,
		anthropicsdk.StopReasonToolUse:   llm.FinishToolCalls,
		anthropicsdk.StopReasonMaxTokens: llm.FinishLength,
		// 上下文窗口满了被截断：与到了输出上限同一个结果（Bedrock 适配器也这样映射）
		anthropicsdk.StopReasonModelContextWindowExceeded: llm.FinishLength,
		anthropicsdk.StopReasonRefusal:                    llm.FinishContentFilter,
		"something_new":                                   "",
	}
	for in, want := range cases {
		if got := finishReasonOf(in); got != want {
			t.Errorf("%s → %q，期望 %q", in, got, want)
		}
	}
}

// 输入含缓存读写；缓存两项另外单列（预算只用输入、输出两个数）
func TestUsageOf_CacheDetails(t *testing.T) {
	u := usageOf(anthropicsdk.Usage{InputTokens: 100, CacheReadInputTokens: 900, CacheCreationInputTokens: 50, OutputTokens: 30})
	if u.InputTokens != 1050 || u.OutputTokens != 30 || u.CacheReadInputTokens != 900 || u.CacheCreationInputTokens != 50 || u.ReasoningOutputTokens != 0 {
		t.Errorf("%+v", u)
	}
}
