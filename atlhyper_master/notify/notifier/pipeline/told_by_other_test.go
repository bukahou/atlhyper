package pipeline

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
)

// 由别人替它说：替它说的那一条真的发出去过，并且那时它已经坏成现在这样；做不到就自己说

// rootTold 源头出事并通知过人；返回它的告警
func (h *harness) rootTold(id string, severity alert.Severity) alert.Alert {
	h.t.Helper()
	h.setIncidentState(id, "incident")
	root := incidentAlert(id, "prod", severity)
	root.StartsAt = h.clock.now()
	h.submit(root)
	h.advance(groupWait)
	h.wantSent(1)
	return root
}

// 源头一出事就跟着开了「低」的那一起，很久以后自己坏了：开始的时刻跟着源头，变坏的时刻不是
func TestToldByRoot_WorsenedLongAfter(t *testing.T) {
	for _, restart := range []bool{false, true} {
		h := newHarness(t)
		h.addReceiver("值班频道")
		root := h.rootTold("node", alert.SeverityMedium)
		h.setIncidentState("coupon", "warning")
		h.link("coupon", "node", "shop/deployment/coupon")
		h.advance(time.Hour)
		if restart {
			h.restart()
			h.link("coupon", "node", "shop/deployment/coupon")
			h.advance(time.Second)
		}

		h.setIncidentState("coupon", "incident")
		child := incidentAlert("coupon", "prod", alert.SeverityHigh)
		child.StartsAt = root.StartsAt.Add(2 * time.Minute)
		h.submit(child)
		h.advance(groupInterval)
		h.wantDeliveries("incident:coupon", "firing/success")
		if body := h.wantSent(2)[1].body; !strings.Contains(body, "源头：") {
			t.Errorf("要写出源头：%s", body)
		}
	}
}

// 前后脚坏的由源头说过了；很久以后它又变重了，源头那条里没有
func TestToldByRoot_RaisedLongAfter(t *testing.T) {
	for _, restart := range []bool{false, true} {
		h := newHarness(t)
		h.addReceiver("值班频道")
		root := h.rootTold("db", alert.SeverityMedium)
		h.link("gw", "db", "shop/service/gw")
		h.setIncidentState("gw", "incident")
		child := incidentAlert("gw", "prod", alert.SeverityMedium)
		child.StartsAt = root.StartsAt.Add(time.Minute)
		child.WorsenedAt = child.StartsAt
		h.submit(child)
		h.advance(groupInterval)
		h.wantDeliveries("incident:gw")
		child.WorsenedAt = time.Time{}
		h.advance(time.Hour)
		if restart {
			h.restart()
			h.link("gw", "db", "shop/service/gw")
			h.advance(groupInterval)
			h.wantDeliveries("incident:gw") // 重启之后不把原来由源头说过的再说一遍
		}

		child.Severity = alert.SeverityCritical
		h.submit(child)
		h.advance(groupInterval)
		h.wantDeliveries("incident:gw", "escalated/success")

		h.setIncidentState("gw", "recovery") // 说过的，恢复也说
		h.submit(resolved(child))
		h.advance(togetherWait) // 源头还没好：等一阵一起说，等不到再单独说
		h.advance(groupInterval)
		h.wantDeliveries("incident:gw", "escalated/success", "resolved/success")
	}
}

// 自己说过的那一起，源头后来升级又说了一次：它的恢复照样说
func TestToldByRoot_OwnVoiceKept(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	root := h.rootTold("db", alert.SeverityMedium)
	h.link("gw", "db", "shop/service/gw")
	h.setIncidentState("gw", "incident")
	h.advance(time.Hour)
	child := incidentAlert("gw", "prod", alert.SeverityHigh)
	h.submit(child)
	h.advance(groupInterval)
	h.wantDeliveries("incident:gw", "firing/success")

	root.Severity = alert.SeverityCritical
	h.submit(root)
	h.advance(groupInterval)
	h.setIncidentState("gw", "recovery")
	h.submit(resolved(child))
	h.advance(togetherWait)
	h.advance(groupInterval)
	h.wantDeliveries("incident:gw", "firing/success", "resolved/success")
}

// 源头说过之后几分钟它也坏了：没有源头重的由源头说着；比源头那条说的还重的自己说
func TestToldByRoot_WorseThanRoot(t *testing.T) {
	for severity, want := range map[alert.Severity][]string{alert.SeverityMedium: nil, alert.SeverityCritical: {"firing/success"}} {
		h := newHarness(t)
		h.addReceiver("值班频道")
		h.rootTold("node", alert.SeverityMedium)
		h.setIncidentState("coupon", "incident")
		h.link("coupon", "node", "shop/deployment/coupon")
		h.advance(5 * time.Minute)
		h.submit(incidentAlert("coupon", "prod", severity))
		h.advance(groupInterval)
		h.wantDeliveries("incident:coupon", want...)
	}
}
