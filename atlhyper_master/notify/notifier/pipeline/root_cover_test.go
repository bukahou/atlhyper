package pipeline

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
)

// 组员在源头下面升级过（被压住），源头先恢复：组员那次升级不再单独补发；源头的恢复通知写出它仍未恢复
func TestMemberNotResentAfterRootRecovers(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.setIncidentState("deploy", "incident")
	h.setIncidentState("gw", "incident")
	h.link("gw", "deploy", "shop/service/gw")
	h.submit(incidentAlert("deploy", "prod", alert.SeverityHigh))
	h.submit(incidentAlert("gw", "prod", alert.SeverityHigh))
	h.advance(groupWait)
	h.wantSent(1)

	h.advance(time.Minute)
	h.setIncidentState("deploy", "recovery")
	h.submit(resolved(incidentAlert("deploy", "prod", alert.SeverityHigh)))
	h.link("gw", "", "")
	h.advance(groupInterval)
	h.advance(groupWait)

	h.wantDeliveries("incident:gw")
	messages := h.wantSent(2)
	if !strings.Contains(messages[1].body, "影响对象") || !strings.Contains(messages[1].body, "仍未恢复 1 个：服务 shop/gw") {
		t.Errorf("源头的恢复通知应写出仍未恢复的影响对象: %s", messages[1].body)
	}
	if stored := h.storedAlert("incident:gw"); stored.SuppressedBy != SuppressedByRootCovered {
		t.Errorf("组员应标记为已由源头的通知覆盖: %+v", stored)
	}

	// 阳性对照：源头恢复之后组员自己又有新的变化（严重度升高），照常单独发
	h.advance(time.Minute)
	h.submit(incidentAlert("gw", "prod", alert.SeverityCritical))
	h.advance(groupInterval)
	h.wantDeliveries("incident:gw", "escalated/success")
}

// 被源头覆盖的组员后来自己恢复：它没有单独发过，也不单独发恢复
func TestCoveredMemberRecoveryNotSent(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.setIncidentState("gw", "incident")
	h.link("gw", "deploy", "shop/service/gw")
	h.submit(incidentAlert("deploy", "prod", alert.SeverityHigh))
	h.submit(incidentAlert("gw", "prod", alert.SeverityHigh))
	h.advance(groupWait)
	h.advance(time.Minute)
	h.submit(resolved(incidentAlert("deploy", "prod", alert.SeverityHigh)))
	h.link("gw", "", "")
	h.advance(groupInterval)
	h.advance(groupWait)
	h.wantSent(2)

	h.setIncidentState("gw", "recovery")
	h.submit(resolved(incidentAlert("gw", "prod", alert.SeverityHigh)))
	h.advance(groupInterval)
	h.wantDeliveries("incident:gw")
	h.wantSent(2)
}

// 重启之后，被源头覆盖的组员仍不补发
func TestCoveredMemberStaysCoveredAfterRestart(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.setIncidentState("gw", "incident")
	h.link("gw", "deploy", "shop/service/gw")
	h.submit(incidentAlert("deploy", "prod", alert.SeverityHigh))
	h.submit(incidentAlert("gw", "prod", alert.SeverityHigh))
	h.advance(groupWait)
	h.advance(time.Minute)
	h.submit(resolved(incidentAlert("deploy", "prod", alert.SeverityHigh)))
	h.link("gw", "", "")
	h.advance(groupInterval)
	h.advance(groupWait)

	h.restart()
	h.advance(groupWait)
	h.advance(groupInterval)
	h.wantDeliveries("incident:gw")
}

// 组员的反复：源头还在进行（只到警告、没有告警）时不单独发；源头升级后，它在源头那条的影响范围里；
// 源头恢复时它还没恢复，源头的恢复通知写出它，它自己不补发
func TestFlappingMemberFoldsIntoRoot(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.setIncidentState("deploy", "warning")
	h.setIncidentState("web", "warning")
	h.link("web", "deploy", "shop/ingress/web")
	h.submit(withKind(incidentAlert("web", "prod", alert.SeverityMedium), alert.KindFlapping))
	h.advance(groupWait)
	h.wantSent(0)

	h.setIncidentState("deploy", "incident")
	h.submit(incidentAlert("deploy", "prod", alert.SeverityHigh))
	h.advance(groupWait)
	messages := h.wantSent(1)
	if !strings.Contains(messages[0].subject, "Deployment shop/deploy") || !strings.Contains(messages[0].body, "影响范围") ||
		!strings.Contains(messages[0].body, "shop/web") {
		t.Errorf("源头那条应列出反复的组员: %+v", messages[0])
	}

	h.advance(time.Minute)
	h.setIncidentState("deploy", "recovery")
	h.submit(resolved(incidentAlert("deploy", "prod", alert.SeverityHigh)))
	h.link("web", "", "")
	h.advance(groupInterval)
	h.advance(groupWait)
	messages = h.wantSent(2)
	if !strings.Contains(messages[1].body, "仍未恢复 1 个") || !strings.Contains(messages[1].body, "shop/web") {
		t.Errorf("源头的恢复通知应写出仍未恢复的反复组员: %s", messages[1].body)
	}
	h.wantDeliveries("incident:web")
}

// 组员的反复挂在只到警告的源头下面，源头一直没升级：组员自己先进入恢复观察 ⇒ 不再补发；
// 阳性对照：源头先结束而组员仍在进行 ⇒ 没有任何人收到过，照常发出
func TestFlappingMemberUnderWarningRoot(t *testing.T) {
	t.Run("组员先结束", func(t *testing.T) {
		h := newHarness(t)
		h.addReceiver("值班频道")
		h.setIncidentState("deploy", "warning")
		h.setIncidentState("web", "warning")
		h.link("web", "deploy", "shop/ingress/web")
		h.submit(withKind(incidentAlert("web", "prod", alert.SeverityMedium), alert.KindFlapping))
		h.advance(groupWait)

		h.setIncidentState("web", "recovery")
		h.link("web", "", "")
		h.advance(groupWait)
		h.advance(groupInterval)
		h.wantDeliveries("incident:web")
	})
	t.Run("源头先结束", func(t *testing.T) {
		h := newHarness(t)
		h.addReceiver("值班频道")
		h.setIncidentState("deploy", "warning")
		h.setIncidentState("web", "warning")
		h.link("web", "deploy", "shop/ingress/web")
		h.submit(withKind(incidentAlert("web", "prod", alert.SeverityMedium), alert.KindFlapping))
		h.advance(groupWait)

		h.setIncidentState("deploy", "recovery")
		h.link("web", "", "")
		h.advance(groupWait)
		h.advance(groupWait)
		if got := h.deliveryKinds("incident:web"); len(got) != 1 {
			t.Errorf("源头没发过任何通知、组员仍在进行：应照常发出，实际 %v", got)
		}
	})
}

// 组员在源头下面时自己先结束（如入口转了恢复观察），之后才解除压住：不补发，即使它当时挂在的源头从没单独发过
func TestMemberEndedUnderRootNotResent(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.setIncidentState("deploy", "incident")
	h.setIncidentState("gw", "incident")
	h.setIncidentState("web", "warning")
	h.link("gw", "deploy", "shop/service/gw")
	h.link("web", "deploy", "shop/ingress/web")
	h.submit(incidentAlert("deploy", "prod", alert.SeverityHigh))
	h.submit(incidentAlert("gw", "prod", alert.SeverityHigh))
	h.submit(withKind(incidentAlert("web", "prod", alert.SeverityMedium), alert.KindFlapping))
	h.advance(groupWait)
	h.wantSent(1)

	// 源头恢复；入口改挂在仍在持续的网关下面
	h.advance(time.Minute)
	h.setIncidentState("deploy", "recovery")
	h.submit(resolved(incidentAlert("deploy", "prod", alert.SeverityHigh)))
	h.link("gw", "", "")
	h.link("web", "gw", "shop/ingress/web")
	h.advance(groupInterval)
	h.advance(groupWait)

	// 入口转恢复观察，关联解除
	h.setIncidentState("web", "recovery")
	h.link("web", "", "")
	h.advance(groupInterval)
	h.advance(groupWait)
	h.wantDeliveries("incident:web")
	h.wantDeliveries("incident:gw")
}

// 源头的恢复通知：在它下面时就已经结束的组员写「已一并恢复」，还没恢复的写「仍未恢复」
func TestRootRecoveryListsImpactOutcome(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.setIncidentState("gw", "incident")
	h.setIncidentState("db", "warning")
	h.link("gw", "deploy", "shop/service/gw")
	h.link("db", "deploy", "shop/service/db")
	h.submit(incidentAlert("deploy", "prod", alert.SeverityHigh))
	h.advance(groupWait)
	h.wantSent(1)

	h.setIncidentState("db", "recovery")
	h.link("db", "", "")
	h.advance(time.Minute)
	h.submit(resolved(incidentAlert("deploy", "prod", alert.SeverityHigh)))
	h.link("gw", "", "")
	h.advance(groupInterval)
	messages := h.wantSent(2)
	body := messages[1].body
	if !strings.Contains(body, "已一并恢复 1 个：服务 shop/db") || !strings.Contains(body, "仍未恢复 1 个：服务 shop/gw") {
		t.Errorf("恢复通知的影响对象不对: %s", body)
	}
}

// 源头的恢复通知：组员还在警告 / 事件中、但风险已回落在确认中的写「已回落，确认中」（与事件页同一个判断，按状态机的回落状态，不比文案），
// 真的还没回落的才写「仍未恢复」
func TestRootRecoveryListsClearingMember(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.setIncidentState("gw", "incident")
	h.setIncidentState("db", "warning")
	h.setIncidentState("mq", "incident")
	h.link("gw", "deploy", "shop/service/gw")
	h.link("db", "deploy", "shop/service/db")
	h.link("mq", "deploy", "shop/service/mq")
	h.submit(incidentAlert("deploy", "prod", alert.SeverityHigh))
	h.advance(groupWait)
	h.wantSent(1)

	h.setIncidentClearing("gw", true)
	h.setIncidentClearing("db", true)
	h.advance(time.Minute)
	h.submit(resolved(incidentAlert("deploy", "prod", alert.SeverityHigh)))
	h.link("gw", "", "")
	h.link("db", "", "")
	h.link("mq", "", "")
	h.advance(groupInterval)
	body := h.wantSent(2)[1].body
	if !strings.Contains(body, "已回落，确认中 2 个：服务 shop/db、服务 shop/gw") || !strings.Contains(body, "仍未恢复 1 个：服务 shop/mq") {
		t.Errorf("恢复通知的影响对象不对: %s", body)
	}
}

// 阳性对照：没有源头的反复照旧单独发
func TestFlappingWithoutRootStillSent(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.submit(withKind(incidentAlert("web", "prod", alert.SeverityMedium), alert.KindFlapping))
	h.advance(groupWait)
	h.wantDeliveries("incident:web", "flapping/success")
}

// 源头归在一组里、由组的那一条通知过：全组恢复之后，受影响的那一起不当成新事再发，组的恢复通知里写出它还没好；它自己又变重了照常发
func TestMemberNotResentAfterRootGroupRecovers(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.setIncidentState("gw", "incident")
	for _, id := range []string{"inc-1", "inc-2", "inc-3"} {
		h.coMember(id, "inc-1")
		h.submit(incidentAlert(id, "prod", alert.SeverityHigh))
	}
	h.link("gw", "inc-1", "shop/service/gw")
	gw := incidentAlert("gw", "prod", alert.SeverityHigh)
	gw.Labels[alert.LabelSubject] = "shop/service/gw"
	h.submit(gw)
	h.advance(groupWait)
	h.advance(groupWait)
	h.wantSent(1)
	h.wantDeliveries("incident:gw")

	h.advance(time.Minute)
	for _, id := range []string{"inc-1", "inc-2", "inc-3"} {
		h.submit(resolved(incidentAlert(id, "prod", alert.SeverityHigh)))
	}
	h.link("gw", "", "")
	h.advance(groupInterval)
	h.advance(groupInterval)
	messages := h.wantSent(2)
	if !strings.Contains(messages[1].body, "仍未恢复 1 个：服务 shop/gw") {
		t.Errorf("组的恢复通知应写出还没好的：%s", messages[1].body)
	}
	h.wantDeliveries("incident:gw")

	gw.Severity = alert.SeverityCritical
	h.submit(gw)
	h.advance(groupInterval)
	h.wantDeliveries("incident:gw", "escalated/success")
}
