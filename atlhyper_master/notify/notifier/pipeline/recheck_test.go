package pipeline

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/store/database"
)

// routeTo 只留一条规则：prod 的（不低于 minSeverity）发给 receiverID
func (h *harness) routeTo(receiverID int64, minSeverity string) {
	h.t.Helper()
	ctx := context.Background()
	rules, err := h.db.NotifyRule.List(ctx)
	if err != nil {
		h.t.Fatal(err)
	}
	for _, r := range rules {
		if err := h.db.NotifyRule.Delete(ctx, r.ID); err != nil {
			h.t.Fatal(err)
		}
	}
	h.addRule(&database.NotifyRule{Name: "生产", Enabled: true, ClusterIDs: []string{"prod"}, MinSeverity: minSeverity, ReceiverIDs: []int64{receiverID}})
}

// configChanges 等重试期间改了配置、原来的接收人不该再收到：改法 → 送达记录上的原因
var configChanges = map[string]struct {
	change func(h *harness, other int64)
	reason string
}{
	"规则改发给别的接收人": {func(h *harness, other int64) { h.routeTo(other, "low") }, errorNotRouted},
	"规则停用、默认门槛更高": {func(h *harness, _ int64) {
		h.routeTo(1, "critical")
		h.setPolicy(func(p *database.NotifyPolicy) { p.MinSeverity = "critical" })
	}, errorBelowMinSeverity},
	"被静默": {func(h *harness, _ int64) {
		h.addSilence(&database.NotifySilence{ClusterID: "prod", Namespace: "shop", StartsAt: h.clock.now(), EndsAt: h.clock.now().Add(time.Hour)})
	}, errorSilenced},
	"事件告警关掉了": {func(h *harness, _ int64) {
		h.setPolicy(func(p *database.NotifyPolicy) { p.IncidentAlertsEnabled = false })
	}, errorSourceDisabled},
}

func wantAbandoned(t *testing.T, d *database.NotifyDelivery, reason string) {
	t.Helper()
	if d.Status != database.NotifyDeliveryAbandoned || d.ErrorKind != reason || d.LastError == "" || d.Attempts != 1 || d.NextAttemptAt != nil {
		t.Errorf("应停下并写明原因 %s：%+v", reason, d)
	}
}

// 说明等重试时配置改了、这个接收人不该再收到：重试之前停下，送达记录写明原因；不转发给新的接收人。重启后接着发的也一样
func TestRetry_NoticeRechecksConfig(t *testing.T) {
	for name, tc := range configChanges {
		for _, restarted := range []bool{false, true} {
			t.Run(name+map[bool]string{false: "", true: "（中间重启过）"}[restarted], func(t *testing.T) {
				h := newHarness(t)
				old, other := h.addReceiver("旧频道"), h.addReceiver("新频道")
				h.routeTo(old, "low")
				h.submit(incidentAlert("api", "prod", alert.SeverityHigh))
				h.advance(groupWait)
				h.wantSent(1)
				h.sender.fail(old, errSendFailed)
				h.notice(claimed("api", "Alice"))
				h.advance(time.Second)
				h.wantNoticeDeliveries("owner_claimed/failed")

				tc.change(h, other)
				if restarted {
					h.restart()
				}
				h.sender.fail(old, nil)
				calls := h.sender.callCount()
				h.advance(30 * time.Second)
				if n := h.sender.callCount() - calls; n != 0 {
					t.Errorf("改了配置之后又发了 %d 次", n)
				}
				rows := h.noticeDeliveries()
				if len(rows) != 1 {
					t.Fatalf("不转发给新的接收人：%+v", rows)
				}
				wantAbandoned(t, rows[0], tc.reason)
			})
		}
	}
}

// 普通告警的重试同样重看
func TestRetry_AlertRechecksConfig(t *testing.T) {
	for name, tc := range configChanges {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			old, other := h.addReceiver("旧频道"), h.addReceiver("新频道")
			h.routeTo(old, "low")
			h.sender.fail(old, errSendFailed)
			h.submit(incidentAlert("api", "prod", alert.SeverityHigh))
			h.advance(groupWait)
			h.wantDeliveries("incident:api", "firing/failed")

			tc.change(h, other)
			h.sender.fail(old, nil)
			h.advance(30 * time.Second)
			h.wantSent(0)
			rows := h.deliveries("incident:api")
			if len(rows) != 1 {
				t.Fatalf("不转发给新的接收人：%+v", rows)
			}
			wantAbandoned(t, rows[0], tc.reason)
		})
	}
}

// 恢复消息等重试时「恢复也通知」关掉了：不再发
func TestRetry_ResolvedTurnedOff(t *testing.T) {
	h := newHarness(t)
	id := h.addReceiver("值班频道")
	h.submit(incidentAlert("api", "prod", alert.SeverityHigh))
	h.advance(groupWait)
	h.sender.fail(id, errSendFailed)
	h.submit(resolved(incidentAlert("api", "prod", alert.SeverityHigh)))
	h.advance(groupInterval)
	h.wantDeliveries("incident:api", "firing/success", "resolved/failed")
	h.setPolicy(func(p *database.NotifyPolicy) { p.NotifyResolved = false })
	h.sender.fail(id, nil)
	h.advance(30 * time.Second)
	h.wantSent(1)
	wantAbandoned(t, h.deliveries("incident:api")[1], errorResolvedDisabled)
}

// 一个批次两条告警，只有一条被静默了：那一条停下，另一条照常重试；后来发成功不改停下那条的记录
func TestRetry_PartOfBatchSilenced(t *testing.T) {
	h := newHarness(t)
	id := h.addReceiver("值班频道")
	h.sender.fail(id, errSendFailed)
	h.submit(incidentAlert("api", "prod", alert.SeverityHigh))
	other := incidentAlert("web", "prod", alert.SeverityHigh)
	other.Labels[alert.LabelNamespace] = "blog"
	h.submit(other)
	h.advance(groupWait)
	h.wantDeliveries("incident:web", "firing/failed")

	h.addSilence(&database.NotifySilence{ClusterID: "prod", Namespace: "shop", StartsAt: h.clock.now(), EndsAt: h.clock.now().Add(time.Hour)})
	h.advance(30 * time.Second) // 还发不出去：停下的不再等重试
	h.sender.fail(id, nil)
	h.advance(2 * time.Minute)
	h.wantSent(1)
	h.wantDeliveries("incident:web", "firing/success")
	wantAbandoned(t, h.deliveries("incident:api")[0], errorSilenced)
}

// 对照：配置没改时照常重试；等重试期间告警升级、按严重度改走另一条规则，已经定了要发给原接收人的那条仍发
func TestRetry_EscalationAloneKeepsReceiver(t *testing.T) {
	for name, restarted := range map[string]bool{"一直在跑": false, "中间重启过": true} {
		t.Run(name, func(t *testing.T) { escalationAloneKeepsReceiver(t, restarted) })
	}
}

func escalationAloneKeepsReceiver(t *testing.T, restarted bool) {
	h := newHarness(t)
	team, oncall := h.addReceiver("开发频道"), h.addReceiver("值班频道")
	h.addRule(&database.NotifyRule{Name: "严重的", Position: 1, Enabled: true, MinSeverity: "critical", ReceiverIDs: []int64{oncall}})
	h.addRule(&database.NotifyRule{Name: "其余", Position: 2, Enabled: true, MinSeverity: "low", ReceiverIDs: []int64{team}})
	h.sender.fail(team, errSendFailed)
	h.submit(incidentAlert("api", "prod", alert.SeverityHigh))
	h.advance(groupWait)
	h.submit(withKind(incidentAlert("api", "prod", alert.SeverityCritical), alert.KindEscalated))
	if restarted {
		h.restart() // 还在分组里等的升级由重复提醒补，这里只看已经在重试的那条
	}
	h.sender.fail(team, nil)
	h.advance(30 * time.Second)
	if rows := h.deliveries("incident:api"); rows[0].Status != database.NotifyDeliverySuccess || rows[0].ReceiverID != team {
		t.Errorf("已经定了发给开发频道的那条应照常重试：%+v", rows[0])
	}
}

// failingRules 读规则时返回错误
type failingRules struct {
	database.NotifyRuleRepository
	err error
}

func (f *failingRules) List(ctx context.Context) ([]*database.NotifyRule, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.NotifyRuleRepository.List(ctx)
}

// 读不到规则不等于不该收：这一轮先不动，读到了照常重试
func TestRetry_RulesUnreadableKeepsBatch(t *testing.T) {
	h := newHarness(t)
	id := h.addReceiver("值班频道")
	h.sender.fail(id, errSendFailed)
	h.submit(incidentAlert("api", "prod", alert.SeverityHigh))
	h.advance(groupWait)
	rules := &failingRules{NotifyRuleRepository: h.db.NotifyRule, err: errors.New("database is locked")}
	h.p.repos.Rules = rules
	h.sender.fail(id, nil)
	h.advance(30 * time.Second)
	h.wantDeliveries("incident:api", "firing/failed")
	rules.err = nil
	h.advance(time.Second)
	h.wantSent(1)
	h.wantDeliveries("incident:api", "firing/success")
}

// 还没来得及发第一次就重启了：重启期间规则改了，同样先重看、不发给旧的接收人
func TestRestoredBatch_RechecksBeforeFirstSend(t *testing.T) {
	h := newHarness(t)
	old, other := h.addReceiver("旧频道"), h.addReceiver("新频道")
	h.routeTo(old, "low")
	h.submit(incidentAlert("api", "prod", alert.SeverityHigh))
	h.advance(groupWait)
	h.wantSent(1)
	h.notice(claimed("api", "Alice"))
	h.wantNoticeDeliveries("owner_claimed/pending")
	h.routeTo(other, "low")
	h.restart()
	h.advance(time.Second)
	h.wantSent(1)
	if d := h.noticeDeliveries()[0]; d.Status != database.NotifyDeliveryAbandoned || d.ErrorKind != errorNotRouted || d.Attempts != 0 {
		t.Errorf("没发过就停下：%+v", d)
	}
}

// 集群失联期间压着的，恢复上线之后还在持续的再说一次；告诉过一次就够的（时钟不对、发布卡住）不再说
func TestHeldThenReleased_ToldOnceStaysQuiet(t *testing.T) {
	for _, once := range []bool{false, true} {
		h := newHarness(t)
		h.addReceiver("值班频道")
		a := incidentAlert("web", "prod", alert.SeverityHigh)
		if once {
			a.Details[alert.DetailProblemSignal], a.Details[alert.DetailOnce] = "clock_off", "clock_off"
		}
		h.submit(a)
		h.advance(groupWait)
		h.wantSent(1)
		h.submit(heartbeatAlert("prod"))
		h.advance(groupInterval)
		h.wantSent(2)
		h.submit(resolved(heartbeatAlert("prod")))
		h.advance(groupInterval)
		if got, want := len(h.deliveries("incident:web")), map[bool]int{false: 2, true: 1}[once]; got != want {
			t.Errorf("告诉过一次就够 %v：发了 %d 次，该 %d 次", once, got, want)
		}
	}
}
