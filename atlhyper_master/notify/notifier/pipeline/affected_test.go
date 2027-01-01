package pipeline

import (
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
)

// affected 模拟引擎发来的被连带对象（这起事件进行期间记下的全部）
func (h *harness) affected(incident string, keys ...string) {
	h.t.Helper()
	h.p.process(submission{affected: &affectedUpdate{root: alert.IncidentFingerprint(incident), keys: keys}})
}

// 被连带、没开事件的对象只写进源头那条的「影响范围」一行（排在受影响的事件之后）；只记下、不单独发
func TestAffectedListedInRootScope(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.link("svc", "deploy", "shop/service/api")
	h.affected("deploy", "_cluster/host/shop.example.com", "shop/ingress/gateway", "shop/service/gateway")
	h.submit(incidentAlert("deploy", "prod", alert.SeverityHigh))
	h.advance(groupWait)

	messages := h.wantSent(1)
	if !strings.Contains(messages[0].body, "影响范围") ||
		!strings.Contains(messages[0].body, "1 个对象：服务 shop/api；另有 3 个对象被连带：对外域名 shop.example.com、入口 shop/gateway、服务 shop/gateway") {
		t.Errorf("源头那条的影响范围应写上被连带的对象：%s", messages[0].body)
	}
}

// 被连带的对象不压别的告警：它自己的告警（这里是 gateway 那一起）照常发，也不带别人的被连带对象
func TestAffectedDoesNotSuppress(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.affected("deploy", "shop/service/gateway")
	h.submit(incidentAlert("gateway", "prod", alert.SeverityHigh))
	h.advance(groupWait)
	messages := h.wantSent(1)
	if strings.Contains(messages[0].body, "被连带") {
		t.Errorf("别的告警不带：%s", messages[0].body)
	}
	h.wantDeliveries("incident:gateway", "firing/success")
}

// 没有受影响的事件、只有被连带的对象：「N 个对象被连带：…」；没有被连带的对象时这一行照旧
func TestImpactedText_AffectedOnly(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.affected("deploy", "shop/service/gateway")
	h.submit(incidentAlert("deploy", "prod", alert.SeverityHigh))
	h.advance(groupWait)
	messages := h.wantSent(1)
	if !strings.Contains(messages[0].body, "1 个对象被连带：服务 shop/gateway") || strings.Contains(messages[0].body, "另有") {
		t.Errorf("只有被连带的对象：%s", messages[0].body)
	}
}
