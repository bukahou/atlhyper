package pipeline

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/aiops"
)

// 归在源头下面、后来自己又坏的：源头早坏了一刻钟以上时单独说一次，写明不是源头带的，紧接着变重（没有重过源头说的）不再说，好了说一声；
// 源头刚坏不久的、是源头带的，都不说
func TestOwnFault_SaidOnce(t *testing.T) {
	for _, c := range []struct {
		name  string
		own   bool
		later time.Duration // 比源头晚坏多久
		want  int
	}{
		{"源头坏了二十分钟之后自己坏的", true, 20 * time.Minute, 1},
		{"源头坏了十分钟", true, 10 * time.Minute, 0},
		{"源头带的", false, 20 * time.Minute, 0},
	} {
		h := newHarness(t)
		h.addReceiver("值班频道")
		h.setIncidentState("db", "incident")
		h.setIncidentState("gw", "incident")
		root := incidentAlert("db", "prod", alert.SeverityHigh)
		root.StartsAt = h.clock.now()
		h.advance(12 * time.Minute) // 源头坏了十二分钟才说
		h.submit(root)
		h.advance(groupWait)
		h.advance(5 * time.Minute)

		said := func(severity alert.Severity, code alert.SummaryCode) alert.Alert {
			a := incidentAlert("gw", "prod", severity)
			a.StartsAt = root.StartsAt.Add(c.later)
			a.Say(alert.SummaryFacts{Code: code, Severity: severity, Problem: &aiops.IncidentProblem{Signal: aiops.SignalAPMLatency, OwnFault: c.own, Level: &aiops.SignalLevel{Unit: aiops.UsualP99Ms, Now: 900}}})
			return a
		}
		h.link("gw", "db", "shop/service/gw")
		h.submit(said(alert.SeverityMedium, alert.SummaryEscalated))
		h.advance(groupWait)
		h.advance(groupInterval)
		messages := h.sender.messages()
		if len(messages) != 1+c.want {
			t.Errorf("%s：发了 %d 条", c.name, len(messages))
			continue
		}
		if c.want == 0 {
			continue
		}
		if !strings.Contains(messages[1].subject, "它自己又坏了，不是 Deployment shop/db 带的") {
			t.Errorf("要写明不是源头带的：%s", messages[1].subject)
		}
		h.advance(time.Minute)
		h.submit(said(alert.SeverityHigh, alert.SummarySeverityRaised))
		h.advance(groupInterval)
		h.wantSent(2)
		h.setIncidentState("gw", "recovery")
		h.submit(resolved(said(alert.SeverityHigh, alert.SummaryRiskCleared)))
		h.link("gw", "", "")
		h.advance(togetherWait)
		h.advance(groupInterval)
		h.wantSent(3)
	}
}
