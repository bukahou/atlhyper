package pipeline

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/cogroup"
	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/aiops"
)

// 同一次发布带出的 7 起：一组合成一条，标题写「同一次发布的 N 个服务」与是哪一次发布；送达记录的代码与参数带应用与提交号
func TestCoGroupRelease_OneMessage(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	rule := cogroup.ReleaseRule(aiops.SyncedRelease{Origin: "argocd", App: "shop", Revision: "abc1234"})
	for _, id := range []string{"inc-1", "inc-2", "inc-3", "inc-4", "inc-5", "inc-6", "inc-7"} {
		h.p.process(submission{coMember: &coMemberUpdate{member: alert.IncidentFingerprint(id), group: alert.CoGroupFingerprint("inc-1"),
			representative: "inc-1", subject: "shop/deployment/" + id, rule: rule}})
		h.submit(podCrashAlert(id, alert.SeverityHigh))
	}
	h.advance(time.Second)
	h.advance(groupWait)
	messages := h.wantSent(1)
	if !strings.Contains(messages[0].subject, "发布 shop（abc1234）之后 7 个服务出了问题") {
		t.Errorf("同一次发布的标题：%+v", messages[0])
	}
	d := h.deliveries(alert.CoGroupFingerprint("inc-1"))
	if len(d) != 1 || d[0].TitleCode != alert.TitleCoGroupRelease || d[0].TitleParams["count"] != "7" ||
		d[0].TitleParams["app"] != "shop" || d[0].TitleParams["revision"] != "abc1234" {
		t.Fatalf("送达记录的标题代码与参数：%+v", d)
	}
}
