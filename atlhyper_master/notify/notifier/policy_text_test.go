package notifier

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/notify/notifier/pipeline"
	"AtlHyper/atlhyper_master/notify/notifier/routing"
	"AtlHyper/atlhyper_master/store/database"
)

// 这起事件适用的通知策略：各种变化发不发、路由结果（门槛、规则、等多久）、源头覆盖，都从配置得出
func TestIncidentPolicyText_FromConfig(t *testing.T) {
	policy := database.DefaultNotifyPolicy()
	timing := routing.Timing{GroupWait: 30 * time.Second, GroupInterval: 5 * time.Minute}
	text := strings.Join(incidentPolicyText(policy, routing.Decision{Timing: timing}, alert.SeverityHigh), "\n")
	for _, want := range []string{"升级为事件（开立时已经说过的不再说）：发「触发」", "先等 30 秒 再发", "5 分钟 内刚发过的", pipeline.RootCoverPolicy} {
		if !strings.Contains(text, want) {
			t.Errorf("应有 %q：\n%s", want, text)
		}
	}
	if strings.Contains(text, "门槛") || strings.Contains(text, "命中通知规则") {
		t.Errorf("没到门槛之下、没命中规则时不写：\n%s", text)
	}

	// 阳性对照：配置变了，说法跟着变
	timing.GroupWait = 2 * time.Minute
	decision := routing.Decision{Timing: timing, BelowMinSeverity: true, Rule: &database.NotifyRule{Name: "夜间值班"}}
	policy.MinSeverity = "critical"
	text = strings.Join(incidentPolicyText(policy, decision, alert.SeverityMedium), "\n")
	for _, want := range []string{"先等 2 分钟 再发", "低于默认策略的门槛（严重）", "命中通知规则「夜间值班」"} {
		if !strings.Contains(text, want) {
			t.Errorf("应有 %q：\n%s", want, text)
		}
	}
}
