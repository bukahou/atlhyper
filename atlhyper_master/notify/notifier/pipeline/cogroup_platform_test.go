package pipeline

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
)

func platformNodeAlert() alert.Alert {
	a := incidentAlert("inc-node", "prod", alert.SeverityHigh)
	a.Labels = map[string]string{alert.LabelSubject: "_cluster/node/node-a", alert.LabelSubjectType: "node"}
	a.Details[alert.DetailProblemSignal], a.Details[alert.DetailProblemReason] = "pod_network", "pods_unreachable"
	return a
}

// 节点出的是集群底层的事：一组合成一条，标题写哪台、什么问题，不写成「不就绪或重启」
func TestCoGroupPlatform_OneMessage(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.nodeMember("inc-node", "_cluster/node/node-a")
	h.submit(platformNodeAlert())
	for _, id := range []string{"inc-a", "inc-b"} {
		h.nodeMember(id, "shop/deployment/"+id)
		h.submit(podCrashAlert(id, alert.SeverityMedium))
	}
	h.advance(time.Second)
	h.advance(groupWait)
	messages := h.wantSent(1)
	if got := messages[0].subject; !strings.Contains(got, "节点 node-a Pod 网络不通（节点本身是通的，上面的 Pod 连不上），连同它一共 3 个对象出了问题") || strings.Contains(got, "重启") {
		t.Errorf("标题：%s", got)
	}
	d := h.deliveries(alert.CoGroupFingerprint("inc-node"))
	if len(d) != 1 || d[0].TitleCode != alert.TitleCoGroupPlatform || d[0].TitleParams["signal"] != "pod_network" || d[0].TitleParams["cause"] != "pods_unreachable" || d[0].TitleParams["node"] != "node-a" {
		t.Errorf("送达记录：%+v", d)
	}
}

// 几个入口先打不开、已经合成一条发了；之后认出是节点出的事、改归过去：原来那一组悄悄收尾，不发「恢复」，另发节点那一条
func TestCoGroup_MembersMoveToNodeGroup(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	ids := []string{"inc-a", "inc-b", "inc-c"}
	for _, id := range ids {
		a := incidentAlert(id, "prod", alert.SeverityCritical)
		a.Details[alert.DetailProbeCheck], a.Details[alert.DetailProbeHost] = alert.ProbeCheckUnreachable, id+".example.com"
		h.p.process(submission{coMember: &coMemberUpdate{member: alert.IncidentFingerprint(id), group: alert.CoGroupFingerprint("inc-a"), representative: "inc-a", subject: "shop/service/" + id, rule: "detector:probe_unreachable"}})
		h.submit(a)
	}
	h.advance(time.Second)
	h.advance(groupWait)
	h.wantSent(1)
	h.nodeMember("inc-node", "_cluster/node/node-a")
	for _, id := range ids {
		h.nodeMember(id, "shop/service/"+id)
	}
	h.submit(platformNodeAlert())
	h.advance(time.Second)
	h.advance(10 * time.Minute)
	for _, m := range h.wantSent(2) {
		if strings.Contains(m.subject+m.body, "恢复") {
			t.Errorf("改归到别的组不是恢复：%+v", m)
		}
	}
}
