package pipeline

import (
	"context"
	"sort"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// notice 同步处理一条说明（绕过队列）
func (h *harness) notice(n alert.Notice) {
	h.t.Helper()
	h.p.process(submission{notice: &n})
}

// noticeDeliveries 全部说明的送达记录，按写入顺序
func (h *harness) noticeDeliveries() []*database.NotifyDelivery {
	h.t.Helper()
	rows, err := h.db.NotifyDelivery.List(context.Background(), database.NotifyDeliveryQueryOpts{})
	if err != nil {
		h.t.Fatal(err)
	}
	var out []*database.NotifyDelivery
	for _, row := range rows {
		if _, isNotice := alert.NoticeIDOf(row.Fingerprint); isNotice {
			out = append(out, row)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (h *harness) wantNoticeDeliveries(want ...string) {
	h.t.Helper()
	var got []string
	for _, row := range h.noticeDeliveries() {
		got = append(got, row.Kind+"/"+row.Status)
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		h.t.Errorf("说明的送达记录是 %v，期望 %v", got, want)
	}
}

func claimed(incidentID, actor string) alert.Notice {
	return alert.Notice{Kind: aiops.ActivityClaimed, IncidentID: incidentID, Details: map[string]string{alert.NoticeDetailActor: actor}}
}

// 事件告警发过之后，认领的说明发给同一批接收人，下一轮就发（不等分组）；事件告警自身的通知状态不变
func TestNoticeFollowsIncidentAlert(t *testing.T) {
	h := newHarness(t)
	receiverID := h.addReceiver("值班频道")
	h.submit(incidentAlert("api", "prod", alert.SeverityHigh))
	h.advance(groupWait)
	h.wantSent(1)
	before := h.storedAlert("incident:api")

	h.notice(claimed("api", "Alice"))
	h.advance(time.Second)
	messages := h.wantSent(2)
	if messages[1].receiverID != receiverID || !strings.Contains(messages[1].subject, "[prod] Deployment shop/api · Alice 认领了这起事件") ||
		!strings.Contains(messages[1].body, "认领") {
		t.Errorf("认领的说明: %+v", messages[1])
	}
	h.wantNoticeDeliveries("owner_claimed/success")
	if d := h.noticeDeliveries()[0]; d.AlertTitle != "shop/deployment/api 风险异常" || d.ReceiverName != "值班频道" {
		t.Errorf("送达记录写事件告警的标题: %+v", d)
	}
	after := h.storedAlert("incident:api")
	if after.NotifyCount != before.NotifyCount || after.LastNotifiedKind != before.LastNotifiedKind || !after.LastNotifiedAt.Equal(*before.LastNotifiedAt) {
		t.Errorf("说明不改事件告警的通知状态: %+v → %+v", before, after)
	}
	h.wantDeliveries("incident:api", "firing/success")

	// 重复提醒照旧从上次通知事件告警的时刻算（满间隔后进分组，再等分组等待）
	h.advance(repeatEvery - time.Second)
	h.advance(groupWait)
	h.wantDeliveries("incident:api", "firing/success", "repeat/success")
}

// 收件人没听说过的事件不发：没有告警、告警还在分组里等、告警没有接收人
func TestNoticeSkippedWhenIncidentNeverAnnounced(t *testing.T) {
	h := newHarness(t)
	h.notice(claimed("nobody-knows", "Alice"))
	h.submit(incidentAlert("api", "prod", alert.SeverityHigh)) // 没有接收人：记 no-receiver
	h.advance(groupWait)
	h.notice(claimed("api", "Alice"))
	h.advance(time.Second)
	h.wantSent(0)
	h.wantNoticeDeliveries()
}

// 事件此刻被静默、事件告警被策略关掉、不到路由的严重度门槛：都不发
func TestNoticeRespectsSilencePolicyAndSeverity(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.submit(incidentAlert("api", "prod", alert.SeverityMedium))
	h.advance(groupWait)
	h.wantSent(1)

	silenceID := h.addSilence(&database.NotifySilence{ClusterID: "prod", Namespace: "shop",
		StartsAt: h.clock.now().Add(-time.Minute), EndsAt: h.clock.now().Add(time.Hour)})
	h.notice(claimed("api", "Alice"))
	if err := h.db.NotifySilence.SetEndsAt(context.Background(), silenceID, h.clock.now()); err != nil { // 提前结束
		t.Fatal(err)
	}

	h.setPolicy(func(p *database.NotifyPolicy) { p.IncidentAlertsEnabled = false })
	h.notice(claimed("api", "Bob"))
	h.setPolicy(func(p *database.NotifyPolicy) { p.IncidentAlertsEnabled = true; p.MinSeverity = "high" })
	h.notice(claimed("api", "Carol"))

	h.advance(time.Second)
	h.wantSent(1)
	h.wantNoticeDeliveries()
}

// 事件已经恢复（告警已结束）：方案后来的结果照样发；转交带上留言
func TestNoticeAfterIncidentResolved(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.submit(incidentAlert("api", "prod", alert.SeverityHigh))
	h.advance(groupWait)
	h.submit(resolved(incidentAlert("api", "prod", alert.SeverityHigh)))
	h.advance(groupInterval) // 恢复通知等满分组间隔
	h.wantSent(2)

	h.notice(alert.Notice{Kind: aiops.ActivityPlanRolledBack, IncidentID: "api", Details: map[string]string{
		alert.NoticeDetailActor: "atlhyper", alert.NoticeDetailPlanTitle: "调大内存", alert.NoticeDetailPlanTarget: "shop/deployment/api"}})
	h.notice(alert.Notice{Kind: aiops.ActivityHandedOff, IncidentID: "api", Details: map[string]string{
		alert.NoticeDetailActor: "Alice", alert.NoticeDetailTo: "Bob", alert.NoticeDetailNote: "我去开会"}})
	h.advance(time.Second)
	messages := h.wantSent(4)
	if !strings.Contains(messages[2].subject, "方案「调大内存」观察期满没达标，已改回原值") || !strings.Contains(messages[2].body, "*对象:* Deployment shop/api") {
		t.Errorf("方案改回去的说明: %+v", messages[2])
	}
	if !strings.Contains(messages[3].subject, "Alice 把这起事件转交给 Bob") || !strings.Contains(messages[3].body, "我去开会") {
		t.Errorf("转交的说明: %+v", messages[3])
	}
	h.wantNoticeDeliveries("plan_rolled_back/success", "owner_handed_off/success")
}

// 按事件告警的路由规则找接收人；规则的分组等待对说明不起作用
func TestNoticeUsesIncidentRoute(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("开发频道")
	oncallID := h.addReceiver("值班频道")
	h.addRule(&database.NotifyRule{Name: "生产", Enabled: true, ClusterIDs: []string{"prod"}, MinSeverity: "low", ReceiverIDs: []int64{oncallID}})
	h.submit(incidentAlert("api", "prod", alert.SeverityHigh))
	h.advance(groupWait)
	h.wantSent(1)

	h.notice(claimed("api", "Alice"))
	h.advance(time.Second)
	if messages := h.wantSent(2); messages[1].receiverID != oncallID {
		t.Errorf("说明应只发给规则里的接收人: %+v", messages[1])
	}
}

// 发送失败按重试间隔重试；重启后从库里取内容接着发
func TestNoticeRetriesAndSurvivesRestart(t *testing.T) {
	h := newHarness(t)
	receiverID := h.addReceiver("值班频道")
	h.submit(incidentAlert("api", "prod", alert.SeverityHigh))
	h.advance(groupWait)
	h.wantSent(1)

	h.sender.fail(receiverID, errSendFailed)
	h.notice(claimed("api", "Alice"))
	h.advance(time.Second)
	h.wantNoticeDeliveries("owner_claimed/failed")

	h.restart()
	h.sender.fail(receiverID, nil)
	h.advance(30 * time.Second)
	messages := h.wantSent(2)
	if !strings.Contains(messages[1].subject, "Alice 认领了这起事件") {
		t.Errorf("重启后接着发的说明: %+v", messages[1])
	}
	h.wantNoticeDeliveries("owner_claimed/success")
	if d := h.noticeDeliveries()[0]; d.Attempts != 2 {
		t.Errorf("尝试次数接着算: %+v", d)
	}
}

// 说明和送达记录一样留 30 天
func TestNoticeCleanup(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.submit(incidentAlert("api", "prod", alert.SeverityHigh))
	h.advance(groupWait)
	h.notice(claimed("api", "Alice"))
	h.advance(time.Second)
	id, _ := alert.NoticeIDOf(h.noticeDeliveries()[0].Fingerprint)

	h.advance(31 * 24 * time.Hour)
	if row, err := h.db.NotifyNotice.Get(context.Background(), id); err != nil || row != nil {
		t.Errorf("30 天后应清掉说明: %+v %v", row, err)
	}
}
