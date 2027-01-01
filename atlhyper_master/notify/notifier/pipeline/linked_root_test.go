package pipeline

import (
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
)

// 归在源头下面、源头自己还没通知过人：先发出的这一条里写是哪个源头；没归在谁下面、源头已经好了的不写；恢复通知不写
func TestFirstNoticeNamesLinkedRoot(t *testing.T) {
	for _, c := range []struct {
		name, state string // 源头那一起此刻的状态；空 = 没归在谁下面
		want        bool
	}{{"源头还在警告", "warning", true}, {"源头已经好了", "recovery", false}, {"没归在谁下面", "", false}} {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			h.addReceiver("值班频道")
			h.setIncidentState("gw", "incident")
			if c.state != "" {
				h.setIncidentState("ledger", c.state)
				h.link("gw", "ledger", "shop/service/gw")
			}
			h.submit(incidentAlert("gw", "prod", alert.SeverityHigh))
			h.advance(groupWait)
			first := h.wantSent(1)[0].subject
			if got := strings.Contains(first, "源头：Deployment shop/ledger"); got != c.want {
				t.Errorf("第一条写了源头 = %v，应为 %v：%s", got, c.want, first)
			}
			h.submit(resolved(incidentAlert("gw", "prod", alert.SeverityHigh)))
			h.advance(groupInterval)
			if closing := h.wantSent(2)[1].subject; strings.Contains(closing, "源头") {
				t.Errorf("恢复通知不写源头：%s", closing)
			}
		})
	}
}
