package pipeline

import (
	"testing"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/aiops"
)

// 没升级过就好了的，按那一条是怎么说的收尾：开立时就告诉过人的发「好了」，说「内存撑满被终止」的安静结束，反复那一条照旧在持续
func TestResolveNeverEscalated(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	killed, flapping := incidentAlert("cache", "prod", alert.SeverityMedium), withKind(incidentAlert("web", "prod", alert.SeverityMedium), alert.KindFlapping)
	killed.Say(alert.SummaryFacts{Code: alert.SummaryMemoryKill, MemoryKill: &aiops.MemoryKill{Container: "cache", Limit: "512Mi"}})
	flapping.Say(alert.SummaryFacts{Code: alert.SummaryFlapping, Count: 3})
	opened := incidentAlert("stock", "prod", alert.SeverityHigh)
	h.submit(killed)
	h.submit(flapping)
	h.submit(opened)
	h.advance(groupWait)
	h.restart()
	for _, a := range []alert.Alert{killed, flapping, opened} {
		over := resolved(a)
		over.NeverEscalated = true
		h.submit(over)
	}
	h.advance(groupInterval)
	if got := h.storedAlert("incident:cache").Status; got != string(alert.StatusResolved) {
		t.Errorf("说内存撑满的那一条该结束：%s", got)
	}
	if got := h.storedAlert("incident:web").Status; got != string(alert.StatusFiring) {
		t.Errorf("反复那一条不该动：%s", got)
	}
	h.wantDeliveries("incident:cache", "firing/success")
	h.wantDeliveries("incident:stock", "firing/success", "resolved/success")
}
