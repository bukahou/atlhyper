package pipeline

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
)

// 没有接收人时，源头那一条已经轮到说了：跟着坏的照样由它代表，发送记录只有源头一条
func TestNoReceiver_RootSpeaksForItsImpacts(t *testing.T) {
	h := newHarness(t)
	for _, id := range []string{"stock", "basket", "logs"} {
		h.openedNow(id, alert.SeverityHigh)
	}
	h.under("basket", "stock")
	h.under("logs", "stock")
	h.submit(incidentAlert("stock", "prod", alert.SeverityHigh))
	h.submit(incidentAlert("basket", "prod", alert.SeverityHigh))
	h.minutes(1)
	h.submit(incidentAlert("logs", "prod", alert.SeverityMedium))
	h.minutes(20)
	h.wantDeliveries("incident:stock", "firing/no-receiver")
	h.wantDeliveries("incident:basket")
	h.wantDeliveries("incident:logs")

	// 之后配上了接收人，事件还在：该补说的补说，跟着坏的由源头那一条写上
	h.addReceiver("值班频道")
	h.advance(repeatEvery)
	h.minutes(2)
	h.wantSent(1)
	h.wantDeliveries("incident:stock", "firing/no-receiver", "firing/success")
}

// 没有接收人、源头那时候还没轮到说：跟着坏的照旧自己记一条；源头好了、它还没好，配上接收人之后照样说
func TestNoReceiver_ImpactLeftAlone(t *testing.T) {
	h := newHarness(t)
	h.openedNow("basket", alert.SeverityHigh)
	h.submit(incidentAlert("basket", "prod", alert.SeverityHigh))
	h.minutes(1)
	h.wantDeliveries("incident:basket", "firing/no-receiver")

	h.openedNow("stock", alert.SeverityHigh)
	h.openedNow("cart", alert.SeverityHigh)
	h.under("cart", "stock")
	h.submit(incidentAlert("stock", "prod", alert.SeverityHigh))
	h.submit(incidentAlert("cart", "prod", alert.SeverityHigh))
	h.minutes(1)
	h.wantDeliveries("incident:cart")
	h.link("cart", "", "")
	h.submit(resolved(incidentAlert("stock", "prod", alert.SeverityHigh)))
	h.addReceiver("值班频道")
	h.advance(repeatEvery + time.Minute)
	h.minutes(2)
	kinds := h.deliveryKinds("incident:cart")
	if len(kinds) == 0 || kinds[len(kinds)-1] != "firing/success" {
		t.Errorf("源头好了、它还没好：要说得出去（%v）", kinds)
	}
}
