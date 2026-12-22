package prompts

import (
	"strings"
	"testing"
)

// 失联关闭的事件：复盘的用户消息不说「已经恢复」，恢复那一行写因失联关闭于何时、实际何时恢复不知道
func TestBuildPostmortemUserPrompt_LostClosed(t *testing.T) {
	got := BuildPostmortemUserPrompt(&IncidentPromptContext{}, PostmortemTimes{LostClosedAt: "2026-10-15T03:00:00+09:00"}, "", nil)
	for _, want := range []string{"因失联关闭于 2026-10-15T03:00:00+09:00", "实际何时恢复不知道"} {
		if !strings.Contains(got, want) {
			t.Errorf("缺 %q：\n%s", want, got)
		}
	}
	if strings.Contains(got, "已经恢复的事件") {
		t.Errorf("失联关闭的不说已经恢复：\n%s", got)
	}
	// 对照：恢复了的照旧
	var recover int64 = 780
	ok := BuildPostmortemUserPrompt(&IncidentPromptContext{}, PostmortemTimes{Recover: &recover}, "", nil)
	if !strings.Contains(ok, "请为以下已经恢复的事件起草复盘") || !strings.Contains(ok, "恢复（开立 → 风险回落；不含之后确认稳定的保持期，进入恢复观察比这晚）：13 分 0 秒") || strings.Contains(ok, "失联") {
		t.Errorf("恢复了的：\n%s", ok)
	}
}
