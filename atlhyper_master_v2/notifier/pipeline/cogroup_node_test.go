package pipeline

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops/cogroup"
	"AtlHyper/atlhyper_master_v2/notifier/alert"
	"AtlHyper/atlhyper_master_v2/wording"
)

// nodeMember 模拟引擎发来的节点组组员（代表是节点那一起）
func (h *harness) nodeMember(member, subject string) {
	h.t.Helper()
	h.p.process(submission{coMember: &coMemberUpdate{member: alert.IncidentFingerprint(member), group: alert.CoGroupFingerprint("inc-node"),
		representative: "inc-node", subject: subject, rule: cogroup.NodeRule("node-a")}})
}

// 节点不就绪或重启时出的事：一组合成一条，标题写哪台节点、几起；送达记录的代码与参数带节点名（⛔ 不从标题文字里取）
func TestCoGroupNode_OneMessage(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	nodeAlert := incidentAlert("inc-node", "prod", alert.SeverityHigh)
	nodeAlert.Labels = map[string]string{alert.LabelSubject: "_cluster/node/node-a", alert.LabelSubjectType: "node"}
	nodeAlert.Details[alert.DetailProblemSignal], nodeAlert.Details[alert.DetailProblemReason] = "node_down", "rebooted"
	h.nodeMember("inc-node", "_cluster/node/node-a")
	h.submit(nodeAlert)
	for _, id := range []string{"inc-a", "inc-b"} {
		h.nodeMember(id, "shop/deployment/"+id)
		h.submit(podCrashAlert(id, alert.SeverityMedium))
	}
	h.advance(time.Second)
	h.advance(groupWait)
	messages := h.wantSent(1)
	if !strings.Contains(messages[0].subject, "节点 node-a 不就绪或重启：3 起事件归成一组") {
		t.Errorf("节点组的标题：%+v", messages[0])
	}
	// 落库再读回之后，同一条用英文写：对象按实体键写成英文，不从中文原文里取
	stored := alertFromRow(h.storedAlert(alert.CoGroupFingerprint("inc-node")))
	english := wording.Of(wording.English)
	if got := stored.TitleText(english); got != "Node node-a is not ready or restarted: 3 incidents in one group" {
		t.Errorf("英文的标题：%s", got)
	}
	if got := stored.SummaryText(english); got != "Incidents on node node-a while it was not ready or restarting: Deployment shop/inc-a, Deployment shop/inc-b, Node node-a (3 in total, including the node). Only the node’s incident is investigated automatically" {
		t.Errorf("英文的那一句：%s", got)
	}
	d := h.deliveries(alert.CoGroupFingerprint("inc-node"))
	if len(d) != 1 || d[0].TitleCode != alert.TitleCoGroupNode || d[0].TitleParams["count"] != "3" || d[0].TitleParams["node"] != "node-a" {
		t.Fatalf("送达记录的标题代码与参数：%+v", d)
	}
	if got := d[0].TitleParams["objects"]; got != "deployment|shop/inc-a,deployment|shop/inc-b,node|node-a" {
		t.Errorf("页面按类型写的几个对象：%s", got)
	}
	if stored := h.storedAlert(alert.CoGroupFingerprint("inc-node")); stored.Severity != string(alert.SeverityHigh) {
		t.Errorf("严重度取组员里最高的（节点那一起）：%s", stored.Severity)
	}
}
