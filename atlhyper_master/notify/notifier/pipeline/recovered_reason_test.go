package pipeline

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/aiops"
)

// 恢复那一句说的是坏的那时的问题：好起来的那一刻剩下的零头不算；送达记录上写的也是它
func TestResolvedSaysWhatWasWrong(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	about := func(signal string, facts alert.SummaryFacts) alert.Alert {
		a := incidentAlert("api", "prod", alert.SeverityHigh)
		a.Details[alert.DetailProblemSignal] = signal
		a.Say(facts)
		return a
	}
	failing := &aiops.IncidentProblem{Signal: aiops.SignalAPMErrors}
	h.submit(about(aiops.SignalAPMErrors, alert.SummaryFacts{Code: alert.SummaryEscalated, Problem: failing, At: testStart}))
	h.advance(groupWait)
	h.advance(time.Hour)
	h.submit(resolved(about(aiops.SignalRuntime, alert.SummaryFacts{Code: alert.SummaryRiskCleared})))
	h.advance(groupWait)
	messages := h.wantSent(2)
	if s := messages[1].subject + messages[1].body; !strings.Contains(s, "链路错误率升高") || strings.Contains(s, "运行时异常") {
		t.Errorf("恢复要说原来是什么问题：%s", s)
	}
	for _, d := range h.deliveries("incident:api") {
		if w := aiops.ParseIncidentWhat(d.What); w == nil || w.Signal != aiops.SignalAPMErrors || w.At.IsZero() {
			t.Errorf("送达记录（%s）写的是 %q", d.Kind, d.What)
		}
	}
}
