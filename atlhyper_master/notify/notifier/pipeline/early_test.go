package pipeline

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
)

// earlyAlert 还没升级、因为到了「高」就先说的
func earlyAlert(id string, severity alert.Severity) alert.Alert {
	a := incidentAlert(id, "prod", severity)
	a.Early = true
	return a
}

// 开立时说过的，升级时不再说一遍；好了说一声
func TestEarly_NotAgainOnEscalation(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.submit(earlyAlert("stock", alert.SeverityHigh))
	h.minutes(5)
	h.submit(incidentAlert("stock", "prod", alert.SeverityHigh))
	h.minutes(10)
	h.wantDeliveries("incident:stock", "firing/success")
	h.submit(resolved(incidentAlert("stock", "prod", alert.SeverityHigh)))
	h.minutes(6)
	h.wantDeliveries("incident:stock", "firing/success", "resolved/success")
}

// 归在源头下面的到了「高」：源头开了、还没说的，等源头说；同一刻都是「高」的也只说源头一条。等到自己升级了、比源头重的不等
func TestEarly_WaitsForItsSource(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.openedNow("node", alert.SeverityMedium)
	h.under("victim", "node")
	h.submit(earlyAlert("victim", alert.SeverityHigh))
	h.minutes(3)
	h.wantSent(0)
	h.submit(incidentAlert("node", "prod", alert.SeverityMedium))
	h.minutes(2)
	h.wantDeliveries("incident:node", "firing/success")
	h.wantDeliveries("incident:victim")

	h.openedNow("stock", alert.SeverityHigh)
	h.submit(earlyAlert("basket", alert.SeverityHigh))
	h.submit(earlyAlert("stock", alert.SeverityHigh))
	h.advance(10 * time.Second) // 归属晚几秒才定
	h.under("basket", "stock")
	h.minutes(10)
	h.wantDeliveries("incident:stock", "firing/success")
	h.wantDeliveries("incident:basket")

	h.openedNow("disk", alert.SeverityMedium)
	h.under("heavy", "disk")
	h.submit(earlyAlert("heavy", alert.SeverityHigh))
	h.minutes(2)
	h.wantDeliveries("incident:heavy")
	h.submit(incidentAlert("heavy", "prod", alert.SeverityHigh))
	h.minutes(6)
	h.wantDeliveries("incident:heavy", "firing/success")
}

// 等不到源头、已经放出来要说的几条比源头重：源头在「分组等待」里才到，它们不收进源头那条更轻的里，和源头写在同一条通知里
func TestHeavierThanSource_SpeaksWhenSourceComesLate(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.openedNow("node", alert.SeverityMedium)
	for _, id := range []string{"basket", "stock"} {
		h.under(id, "node")
		h.submit(incidentAlert(id, "prod", alert.SeverityHigh))
		h.advance(10 * time.Second)
	}
	h.submit(incidentAlert("node", "prod", alert.SeverityMedium))
	h.minutes(8)
	h.wantDeliveries("incident:basket", "firing/success")
	h.wantDeliveries("incident:stock", "firing/success")
	h.wantDeliveries("incident:node", "firing/success")
	h.wantSent(1)
}

// 说过之后有一阵由别的一条替它说着、又放出来了：没有更重就不再当新的说一遍
func TestStoodInFor_NotToldAgain(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.submit(incidentAlert("entry", "prod", alert.SeverityCritical))
	h.minutes(1)
	h.wantDeliveries("incident:entry", "firing/success")
	h.link("entry", "deploy", "shop/ingress/entry")
	h.submit(incidentAlert("deploy", "prod", alert.SeverityCritical))
	h.minutes(1)
	h.link("entry", "", "")
	h.minutes(10)
	h.wantDeliveries("incident:entry", "firing/success")
	if last := h.wantSent(2)[1]; !strings.Contains(last.subject, "deploy") && !strings.Contains(last.body, "deploy") {
		t.Errorf("第二条是源头的：%s", last.subject)
	}
}
