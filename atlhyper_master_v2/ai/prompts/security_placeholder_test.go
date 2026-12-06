package prompts

import (
	"strings"
	"testing"

	"AtlHyper/atlhyper_master_v2/ai/toolbase/scrub"
)

// 安全约束告诉模型占位是什么、不要猜原值、不要绕路去取或向用户要；占位的开头从兜底的常量渲染（改了这里跟着变）
func TestSecurityMentionsPlaceholder(t *testing.T) {
	if !strings.Contains(Security, scrub.PlaceholderPrefix+"…>") {
		t.Errorf("安全约束里没有占位的写法 %q", scrub.PlaceholderPrefix)
	}
	for _, want := range []string{"不要猜测原值", "向用户索要"} {
		if !strings.Contains(Security, want) {
			t.Errorf("安全约束里没有「%s」", want)
		}
	}
	for _, build := range []string{BuildChatPrompt(3), BuildAnalysisPrompt(3, "submit_report"), BuildPostmortemPrompt(5, 3, "submit_postmortem")} {
		if !strings.Contains(build, scrub.PlaceholderPrefix) {
			t.Error("系统提示词没带上安全约束里的占位说明")
		}
	}
}
