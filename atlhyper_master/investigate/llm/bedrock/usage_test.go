package bedrock

import (
	"testing"

	"AtlHyper/atlhyper_master/investigate/llm"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"
)

// Converse 的输入不含缓存读写：合计成通用口径；没设缓存点时缓存为 0，输入与原来一致
func TestUsageOf(t *testing.T) {
	u := usageOf(&types.TokenUsage{InputTokens: aws.Int32(100), OutputTokens: aws.Int32(20), CacheReadInputTokens: aws.Int32(400), CacheWriteInputTokens: aws.Int32(10)})
	if u.InputTokens != 510 || u.CacheReadInputTokens != 400 || u.CacheCreationInputTokens != 10 || u.OutputTokens != 20 {
		t.Errorf("%+v", u)
	}
	if u := usageOf(&types.TokenUsage{InputTokens: aws.Int32(100), OutputTokens: aws.Int32(20)}); u.InputTokens != 100 {
		t.Errorf("没有缓存时不变：%+v", u)
	}
}

func TestFinishReasonOf(t *testing.T) {
	cases := map[types.StopReason]llm.FinishReason{
		types.StopReasonEndTurn: llm.FinishStop, types.StopReasonToolUse: llm.FinishToolCalls,
		types.StopReasonMaxTokens: llm.FinishLength, types.StopReasonContentFiltered: llm.FinishContentFilter, "new": "",
	}
	for in, want := range cases {
		if got := finishReasonOf(in); got != want {
			t.Errorf("%q → %q，期望 %q", in, got, want)
		}
	}
}
