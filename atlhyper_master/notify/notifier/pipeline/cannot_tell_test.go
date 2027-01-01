package pipeline

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/store/database"
)

// linkNear 归在 root 下面，near 是与它前后脚坏的那个上游
func (h *harness) linkNear(child, root, near string) {
	h.t.Helper()
	link := &linkUpdate{child: alert.IncidentFingerprint(child), root: alert.IncidentFingerprint(root), subject: "shop/service/" + child}
	if near != "" {
		link.near = alert.IncidentFingerprint(near)
	}
	h.p.process(submission{link: link})
}

// 一个接一个晚坏的：近处替它说的那个自己正由源头说着、没单独发过，不算有人替它说
func TestToldByNear_NearNeverSpoke(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.rootTold("db", alert.SeverityCritical)
	for _, step := range []struct {
		id, near string
		after    time.Duration
	}{{"cart", "", 10 * time.Minute}, {"gw", "cart", 10 * time.Minute}, {"web", "gw", 14 * time.Minute}} {
		h.advance(step.after - groupWait)
		h.setIncidentState(step.id, "incident")
		h.linkNear(step.id, "db", step.near)
		h.submit(incidentAlert(step.id, "prod", alert.SeverityCritical))
		h.advance(groupWait)
	}
	h.advance(6 * time.Hour)
	h.wantDeliveries("incident:cart")
	if kinds := h.deliveryKinds("incident:gw"); len(kinds) == 0 || kinds[0] != "firing/success" {
		t.Errorf("第二个没有人替它说，该自己说：%v", kinds)
	}
	h.wantDeliveries("incident:web") // 与它前后脚坏的 gw 说过了
}

// 源头那一条自己发不出去（不到最低严重度、被静默、没有接收人），受影响的照自己的规则发
func TestToldByRoot_RootCannotSpeak(t *testing.T) {
	for name, mute := range map[string]func(h *harness){
		"不到最低严重度": func(h *harness) {
			h.setPolicy(func(p *database.NotifyPolicy) { p.MinSeverity = string(alert.SeverityHigh) })
		},
		"被静默": func(h *harness) {
			h.addSilence(&database.NotifySilence{Subject: "shop/deployment/db",
				StartsAt: h.clock.now().Add(-time.Minute), EndsAt: h.clock.now().Add(24 * time.Hour)})
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			h.addReceiver("值班频道")
			mute(h)
			h.setIncidentState("db", "incident")
			h.setIncidentState("gw", "incident")
			h.link("gw", "db", "shop/service/gw")
			h.submit(incidentAlert("db", "prod", alert.SeverityMedium))
			h.submit(incidentAlert("gw", "prod", alert.SeverityCritical))
			h.advance(groupWait)
			h.advance(groupWait)
			h.wantDeliveries("incident:db")
			h.wantDeliveries("incident:gw", "firing/success")
		})
	}
}

// 组的那一条发不出去（代表所在的命名空间被静默）：不在静默里的组员自己说
func TestToldByGroup_GroupCannotSpeak(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.addSilence(&database.NotifySilence{Namespace: "shop", StartsAt: h.clock.now().Add(-time.Minute), EndsAt: h.clock.now().Add(24 * time.Hour)})
	h.nodeMember("inc-node", "shop/deployment/inc-node")
	h.submit(incidentAlert("inc-node", "prod", alert.SeverityHigh))
	other := podCrashAlert("inc-a", alert.SeverityMedium)
	other.Labels[alert.LabelNamespace] = "web"
	h.nodeMember("inc-a", "web/deployment/inc-a")
	h.submit(other)
	h.advance(time.Second)
	h.advance(groupWait)
	h.advance(groupWait)
	h.wantDeliveries(alert.CoGroupFingerprint("inc-node"))
	h.wantDeliveries("incident:inc-node")
	h.wantDeliveries("incident:inc-a", "firing/success")
}

// 组说过很久之后才坏的组员：组的那一条里没有，自己说
func TestToldByGroup_MemberWorsenedLongAfter(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.nodeMember("inc-node", "_cluster/node/node-a")
	h.submit(incidentAlert("inc-node", "prod", alert.SeverityHigh))
	for _, id := range []string{"inc-a", "inc-b"} {
		h.nodeMember(id, "shop/deployment/"+id)
	}
	h.submit(podCrashAlert("inc-a", alert.SeverityMedium))
	h.advance(time.Second)
	h.advance(groupWait)
	h.wantSent(1)

	h.advance(time.Hour)
	h.submit(podCrashAlert("inc-b", alert.SeverityHigh))
	h.advance(groupInterval)
	h.wantDeliveries("incident:inc-a")
	h.wantDeliveries("incident:inc-b", "firing/success")
}

// 「集群失联」自己被静默时，不拿它压别的告警
func TestToldByOffline_HeartbeatSilenced(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.addSilence(&database.NotifySilence{Subject: "agent", StartsAt: h.clock.now().Add(-time.Minute), EndsAt: h.clock.now().Add(24 * time.Hour)})
	offline := heartbeatAlert("prod")
	offline.Labels = map[string]string{alert.LabelSubject: "agent"}
	h.submit(offline)
	h.submit(incidentAlert("api", "prod", alert.SeverityHigh))
	h.advance(groupWait)
	h.wantDeliveries("incident:api", "firing/success")
}

// 恢复还没发出去又触发：收到的人眼里一直在持续，不另发；但比说过的那一条重了，要说
func TestReopenBeforeResolvedWasSent_Worse(t *testing.T) {
	for severity, want := range map[alert.Severity][]string{alert.SeverityMedium: {"firing/success"}, alert.SeverityCritical: {"firing/success", "escalated/success"}} {
		h := newHarness(t)
		h.addReceiver("值班频道")
		a := h.rootTold("api", alert.SeverityMedium)
		h.advance(time.Minute)
		h.submit(resolved(a))
		h.advance(10 * time.Second)
		a.Severity = severity
		h.submit(a)
		h.advance(groupInterval)
		h.advance(groupInterval)
		h.wantDeliveries("incident:api", want...)
	}
}
