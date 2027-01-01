package pipeline

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
)

// entryAlert 自带检测（从外面打不开）开的那起：主体是域名背后的入口实体
func entryAlert(id string) alert.Alert {
	a := incidentAlert(id, "prod", alert.SeverityHigh)
	subject := "shop/ingress/" + id
	a.Title = subject + " 从外面打不开"
	a.Labels = map[string]string{alert.LabelNamespace: "shop", alert.LabelSubject: subject, alert.LabelSubjectType: "ingress"}
	return a
}

// runEntryUnderGateway 网关只到警告时入口开立（单独发）→ 下一轮归并把入口挂到网关下 → 网关升级 → 入口恢复 → 网关恢复。
// linked = false 时没有这条关联（检测开的事件不参与归并时的样子）
func runEntryUnderGateway(t *testing.T, linked bool) *harness {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.setIncidentState("entry", "incident")
	h.submit(entryAlert("entry"))
	h.advance(groupWait)
	if linked {
		h.link("entry", "gateway", "shop/ingress/entry")
	}

	h.advance(time.Minute)
	h.setIncidentState("gateway", "incident")
	h.submit(incidentAlert("gateway", "prod", alert.SeverityHigh))
	h.advance(groupInterval)

	h.advance(time.Minute)
	h.setIncidentState("entry", "recovery")
	h.submit(resolved(entryAlert("entry")))
	if linked {
		h.link("entry", "", "") // 进入恢复观察的那一轮关联解除
	}
	h.advance(groupInterval)

	h.advance(time.Minute)
	h.setIncidentState("gateway", "recovery")
	h.submit(resolved(incidentAlert("gateway", "prod", alert.SeverityHigh)))
	h.advance(groupInterval)
	return h
}

// 检测开的入口那起挂到网关下：4 条变 3 条 —— 入口开立仍单独发（那时网关还没有在持续的告警），
// 网关升级那条的影响范围里有入口，入口恢复由源头覆盖不单独发，网关恢复那条写入口已一并恢复
func TestDetectorMemberFoldsIntoRoot(t *testing.T) {
	h := runEntryUnderGateway(t, true)
	messages := h.wantSent(3)
	if !strings.Contains(messages[1].body, "影响范围") || !strings.Contains(messages[1].body, "shop/entry") {
		t.Errorf("网关升级那条应在影响范围里列入口: %s", messages[1].body)
	}
	if !strings.Contains(messages[2].body, "影响对象") || !strings.Contains(messages[2].body, "shop/entry") {
		t.Errorf("网关恢复那条应写出入口已一并恢复: %s", messages[2].body)
	}
	h.wantDeliveries("incident:entry", "firing/success")
}

// 对照：没有关联时四条各发各的
func TestDetectorMemberWithoutLinkSendsFour(t *testing.T) {
	h := runEntryUnderGateway(t, false)
	h.wantSent(4)
	h.wantDeliveries("incident:entry", "firing/success", "resolved/success")
}
