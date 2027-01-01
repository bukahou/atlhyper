package source

import (
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/store/database"
)

// 事件的通知策略写成给人读的几行：从策略与 IncidentAlert 的实际判断得出，配置变了跟着变
func TestIncidentPolicyLines_FollowPolicy(t *testing.T) {
	policy := database.DefaultNotifyPolicy()
	text := strings.Join(IncidentPolicyLines(policy), "\n")
	for _, want := range []string{
		"开立，严重度「高」以上（或没升级就升到「高」）：发「触发」",
		"开立，严重度「中」「低」：不发",
		"警告反复：24 小时内第 3 次发生时发「反复」",
		"升级为事件（开立时已经说过的不再说）：发「触发」",
		"事件中严重度升高：发「升级」",
		"升级过的事件恢复后又出现：发「复发」",
		"升级过的事件进入恢复观察：发「恢复」",
		"没升级过的事件进入恢复观察：开立时告诉过人的发「恢复」，其余不发",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("出厂策略应有 %q：\n%s", want, text)
		}
	}

	// 阳性对照：配置变了，说法跟着变
	policy.WarningFlapThreshold = 5
	policy.NotifyResolved = false
	text = strings.Join(IncidentPolicyLines(policy), "\n")
	for _, want := range []string{"警告反复：24 小时内第 5 次发生时发「反复」", "升级过的事件进入恢复观察：不发"} {
		if !strings.Contains(text, want) {
			t.Errorf("改了阈值与恢复通知后应有 %q：\n%s", want, text)
		}
	}
	policy.WarningFlapThreshold = 0
	policy.IncidentAlertsEnabled = false
	text = strings.Join(IncidentPolicyLines(policy), "\n")
	for _, want := range []string{"警告反复：不发", "升级为事件（开立时已经说过的不再说）：不发", "事件中严重度升高：不发"} {
		if !strings.Contains(text, want) {
			t.Errorf("关掉事件告警后应有 %q：\n%s", want, text)
		}
	}
}
