package pipeline

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/cogroup"
	"AtlHyper/atlhyper_master/notify/notifier/alert"
)

// replicaMember 模拟引擎发来的副本组组员
func (h *harness) replicaMember(member, group string) {
	h.t.Helper()
	h.p.process(submission{coMember: &coMemberUpdate{member: alert.IncidentFingerprint(member), group: alert.CoGroupFingerprint(group),
		representative: group, subject: "shop/pod/" + member, rule: cogroup.ReplicaRule("shop", "StoreCluster", "container_crash", "OOMKilled", "cache")}})
}

// podCrashAlert 状态机开的「容器被结束」事件的告警
func podCrashAlert(id string, severity alert.Severity) alert.Alert {
	a := incidentAlert(id, "prod", severity)
	a.Labels = map[string]string{alert.LabelNamespace: "shop", alert.LabelSubject: "shop/pod/" + id, alert.LabelSubjectType: "pod"}
	a.Details[alert.DetailProblemSignal], a.Details[alert.DetailProblemReason] = "container_crash", "OOMKilled"
	return a
}

// 同一组副本先后出同样的事：一组合成一条，标题写几个 Pod、什么问题；组员达到 3 起时组的严重度至少到「高」，照发升级
func TestCoGroupReplicas_TitleAndSeverityFloor(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	for _, id := range []string{"cache-0", "cache-1"} {
		h.replicaMember(id, "cache-0")
		h.submit(podCrashAlert(id, alert.SeverityMedium))
	}
	h.advance(time.Second)
	h.advance(groupWait)
	messages := h.wantSent(1)
	// 什么问题经同一个说法写成话，不露原因码
	if !strings.Contains(messages[0].subject, "2 个 Pod 先后出同样的问题：容器异常（内存超限被终止）") || strings.Contains(messages[0].subject, "OOMKilled") {
		t.Errorf("副本组的标题：%+v", messages[0])
	}
	d := h.deliveries(alert.CoGroupFingerprint("cache-0"))
	if len(d) != 1 || d[0].TitleCode != alert.TitleCoGroupReplicas || d[0].TitleParams["count"] != "2" ||
		d[0].TitleParams["signal"] != "container_crash" || d[0].TitleParams["cause"] != "OOMKilled" {
		t.Fatalf("送达记录的标题代码与参数：%+v", d)
	}
	if stored := h.storedAlert(alert.CoGroupFingerprint("cache-0")); stored.Severity != string(alert.SeverityMedium) {
		t.Errorf("2 起时严重度照组员的：%s", stored.Severity)
	}

	// 第 3 起加入：组的严重度至少「高」，发一条升级
	h.advance(time.Minute)
	h.replicaMember("cache-2", "cache-0")
	h.submit(podCrashAlert("cache-2", alert.SeverityMedium))
	h.advance(time.Second)
	h.advance(groupInterval)
	if stored := h.storedAlert(alert.CoGroupFingerprint("cache-0")); stored.Severity != string(alert.SeverityHigh) {
		t.Errorf("3 起时组至少是高：%s", stored.Severity)
	}
	h.wantDeliveries(alert.CoGroupFingerprint("cache-0"), "firing/success", "escalated/success")
}
