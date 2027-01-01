package pipeline

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
)

// 源头早就开着、说过了，隔了一刻钟以上才坏的：照样归在它下面，但自己也通知一次，写上源头；前后脚坏的照旧由源头说
func TestLateMemberSpeaksForItself(t *testing.T) {
	for _, tc := range []struct {
		after time.Duration
		speak bool
	}{{12 * time.Minute, false}, {16 * time.Minute, true}} {
		h := newHarness(t)
		h.addReceiver("值班频道")
		h.setIncidentState("db", "incident")
		h.setIncidentState("gw", "incident")
		root := incidentAlert("db", "prod", alert.SeverityHigh)
		root.StartsAt = h.clock.now()
		h.submit(root)
		h.advance(groupWait)
		h.wantSent(1)

		h.advance(tc.after)
		h.link("gw", "db", "shop/service/gw")
		late := incidentAlert("gw", "prod", alert.SeverityHigh)
		late.StartsAt = root.StartsAt.Add(tc.after)
		h.submit(late)
		h.advance(groupInterval)
		if !tc.speak {
			h.wantDeliveries("incident:gw")
			h.wantSent(1)
			continue
		}
		h.wantDeliveries("incident:gw", "firing/success")
		messages := h.wantSent(2)
		if !strings.Contains(messages[1].body, "源头：") {
			t.Errorf("它自己的那一条要写出源头: %s", messages[1].body)
		}

		h.setIncidentState("gw", "recovery") // 说过的，恢复也说
		h.submit(resolved(late))
		h.advance(togetherWait) // 源头还没好：等一阵一起说，等不到再单独说
		h.advance(groupInterval)
		h.wantDeliveries("incident:gw", "firing/success", "resolved/success")
	}
}

// 几个一起晚坏的：由其中最上游的那个说，别的写在它的影响范围里
func TestLateMembersCoveredByNearOne(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	for _, id := range []string{"db", "cart", "gw"} {
		h.setIncidentState(id, "incident")
	}
	root := incidentAlert("db", "prod", alert.SeverityMedium)
	root.StartsAt = h.clock.now()
	h.submit(root)
	h.advance(groupWait)
	h.wantSent(1)

	h.advance(2 * time.Hour)
	h.link("cart", "db", "shop/service/cart")
	h.p.process(submission{link: &linkUpdate{child: alert.IncidentFingerprint("gw"), root: alert.IncidentFingerprint("db"), near: alert.IncidentFingerprint("cart"), subject: "shop/service/gw"}})
	for _, id := range []string{"cart", "gw"} {
		late := incidentAlert(id, "prod", alert.SeverityHigh)
		late.StartsAt = root.StartsAt.Add(2 * time.Hour)
		h.submit(late)
	}
	h.advance(groupInterval)
	h.wantDeliveries("incident:cart", "firing/success")
	h.wantDeliveries("incident:gw")
	messages := h.wantSent(2)
	if !strings.Contains(messages[1].body, "shop/gw") {
		t.Errorf("一起晚坏的要写在影响范围里: %s", messages[1].body)
	}
}
