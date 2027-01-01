package pipeline

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/aiops"
)

// under 引擎把 child 归到 root 下面
func (h *harness) under(child, root string) {
	h.t.Helper()
	h.p.process(submission{link: &linkUpdate{child: alert.IncidentFingerprint(child), root: alert.IncidentFingerprint(root), subject: "shop/deployment/" + child}})
}

func (h *harness) minutes(n int) {
	for range n {
		h.advance(time.Minute)
	}
}

// openedNow 事件刚开立、还没到该告诉人的时候
func (h *harness) openedNow(id string, severity alert.Severity) {
	h.setIncidentState(id, string(aiops.StateWarning))
	h.incidents.mu.Lock()
	defer h.incidents.mu.Unlock()
	if h.incidents.created == nil {
		h.incidents.created, h.incidents.severity = map[string]time.Time{}, map[string]string{}
	}
	h.incidents.created[id], h.incidents.severity[id] = h.clock.now(), string(severity)
}

// 被带坏的先到了该告诉人的时候：等源头一起说，只有源头一条；「严重」的不等
func TestLateSource_WaitsForIt(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.openedNow("source", alert.SeverityHigh)
	h.under("victim", "source")
	h.minutes(2)
	h.submit(deploymentAlert("victim", alert.SeverityHigh))
	h.minutes(2)
	h.wantSent(0)
	h.submit(deploymentAlert("source", alert.SeverityHigh))
	h.minutes(2)
	if m := h.wantSent(1)[0]; !strings.Contains(m.subject, "shop/source") {
		t.Errorf("该只说源头：%+v", m)
	}
	h.minutes(10)
	h.wantSent(1)

	h.openedNow("late", alert.SeverityHigh)
	h.under("down", "late")
	h.submit(deploymentAlert("down", alert.SeverityCritical))
	h.minutes(6)
	if m := h.wantSent(2)[1]; !strings.Contains(m.subject, "shop/down") {
		t.Errorf("「严重」的不等：%+v", m)
	}
}

// 源头开的时候比它轻：不等，它自己说
func TestLateSource_LighterSourceIsNotWaitedFor(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.openedNow("source", alert.SeverityMedium)
	h.under("victim", "source")
	h.submit(deploymentAlert("victim", alert.SeverityHigh))
	h.minutes(1)
	if m := h.wantSent(1)[0]; !strings.Contains(m.subject, "shop/victim") {
		t.Errorf("该当场说：%+v", m)
	}
}

// 源头一直没到该告诉人的时候：最多等五分钟，自己说，写上源头
func TestLateSource_GivesUp(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.openedNow("source", alert.SeverityHigh)
	h.under("victim", "source")
	h.submit(deploymentAlert("victim", alert.SeverityHigh))
	h.minutes(4)
	h.wantSent(0)
	h.minutes(3)
	if m := h.wantSent(1)[0]; !strings.Contains(m.subject, "shop/victim") || !strings.Contains(m.body, "shop/source") {
		t.Errorf("等满了自己说，写上源头：%+v", m)
	}
	h.minutes(20)
	h.wantSent(1)
}

// 入口先说了、写明了背后是谁：源头随后不另说，源头下面别的也不另说；入口好了源头还没好，写上还没好的是它，它好了再说
func TestLateSource_ToldByEntry(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.openedNow("source", alert.SeverityHigh)
	entry := probeAlert("entry", alert.SeverityCritical)
	entry.SummaryFacts = &alert.SummaryFacts{Code: alert.SummaryDetector, Detector: &aiops.DetectorTrigger{Key: "probe_unreachable", Target: "entry.example.com", Value: 3}, Behind: &aiops.EntryBehind{Subject: "shop/deployment/source", Desired: 1}}
	h.under("entry", "source")
	h.under("caller", "source")
	h.submit(entry)
	h.minutes(1)
	h.wantSent(1)
	h.minutes(4)
	h.submit(deploymentAlert("source", alert.SeverityHigh))
	h.setIncidentState("source", string(aiops.StateIncident))
	h.submit(deploymentAlert("caller", alert.SeverityMedium))
	h.minutes(8)
	h.wantSent(1)
	if got := h.storedAlert(alert.IncidentFingerprint("source")).SuppressedBy; got != SuppressedByAffected {
		t.Errorf("源头记成 %q", got)
	}
	h.setIncidentState("caller", string(aiops.StateRecovery))
	h.submit(resolved(deploymentAlert("caller", alert.SeverityMedium)))
	h.submit(resolved(entry))
	h.minutes(9)
	h.wantSent(1)
	h.minutes(4)
	if m := h.wantSent(2)[1]; !strings.Contains(m.body, "仍未恢复 1 个：Deployment shop/source") {
		t.Errorf("入口好了、源头还没好：%+v", m)
	}
	h.setIncidentState("source", string(aiops.StateRecovery))
	h.submit(resolved(deploymentAlert("source", alert.SeverityHigh)))
	h.minutes(12)
	if m := h.wantSent(3)[2]; !strings.Contains(m.subject, "shop/source · 风险已回落") {
		t.Errorf("源头后来好了也说一声：%+v", m)
	}
}

// 入口说过之后源头比那时说的更重：它自己说
func TestLateSource_HeavierThanTold(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.openedNow("source", alert.SeverityHigh)
	h.under("victim", "source")
	h.submit(deploymentAlert("victim", alert.SeverityMedium))
	h.minutes(7)
	h.wantSent(1)
	h.submit(deploymentAlert("source", alert.SeverityHigh))
	h.minutes(6)
	if m := h.wantSent(2)[1]; !strings.Contains(m.subject, "shop/source") {
		t.Errorf("源头更重，该自己说：%+v", m)
	}
}
