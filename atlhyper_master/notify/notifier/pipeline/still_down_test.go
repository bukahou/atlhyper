package pipeline

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/notify/notifier/source"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// blindIncident 一起发布时从外面打不开的事件：到点了读不到数据（overdue），数据回来还坏着（stillDown）、好了（recovered）
type blindIncident struct {
	h      *harness
	policy *database.NotifyPolicy
	broke  time.Time
}

func newBlindIncident(h *harness) *blindIncident {
	return &blindIncident{h: h, broke: h.clock.now().Add(-20 * time.Minute),
		policy: &database.NotifyPolicy{IncidentAlertsEnabled: true, NotifyResolved: true, WarningFlapThreshold: 3}}
}

func (b *blindIncident) happens(kind aiops.TransitionKind, change func(*aiops.IncidentTransition)) {
	b.h.t.Helper()
	t := aiops.IncidentTransition{Kind: kind, IncidentID: "web", ClusterID: "prod", SubjectKey: "shop/ingress/web", FromState: aiops.StateIncident, ToState: aiops.StateIncident,
		Severity: "critical", ReachedIncident: true, EpisodeStartedAt: b.broke, At: b.h.clock.now(), Detector: &aiops.DetectorTrigger{Key: "probe_unreachable", Target: "shop.example.com", Value: 8}}
	if change != nil {
		change(&t)
	}
	if a, produced := source.IncidentAlert(t, b.policy); produced {
		b.h.submit(a)
	}
}

// overdue 发布到点了，读不到数据：五分钟前起就看不到
func (b *blindIncident) overdue(reason string) {
	b.happens(aiops.TransitionExpectedOverdue, func(t *aiops.IncidentTransition) {
		t.Detector.Value = 0
		t.Overdue = &aiops.ExpectedOverdueDetail{Kind: aiops.ExpectedKindRollout, Label: "web", Reason: reason}
		if reason == aiops.OverdueCannotTell {
			t.BlindFrom = t.At.Add(-5 * time.Minute)
		}
	})
}

func (b *blindIncident) stillDown() { b.happens(aiops.TransitionStillDown, nil) }

func (b *blindIncident) recovered() { b.happens(aiops.TransitionRecoveryStarted, nil) }

// 说过「不知道好没好」，数据回来还坏着：补一条，按真的严重度，写明从几点坏到现在、哪一段看不到；之后再确认多少次都不再说，重启后也是
func TestStillDown_SaidOnce(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	b := newBlindIncident(h)
	b.overdue(aiops.OverdueCannotTell)
	h.advance(groupWait)
	if first := h.wantSent(1)[0].subject; first != "[prod] 中 · 入口 shop/web · 读不到数据，不知道好没好；发布 web 已经到点了" {
		t.Fatalf("先说不知道：%s", first)
	}
	h.advance(10 * time.Minute)
	b.stillDown()
	h.advance(groupWait)
	second := h.wantSent(2)[1].subject
	if want := "[prod] 严重 · 入口 shop/web · 数据回来了，还没好：shop.example.com 从外面打不开，连着 8 次了；从 11-15 09:40 UTC 坏到现在，09:55 到 10:10 读不到数据"; second != want {
		t.Errorf("补的那一条：\n%s\n期望：\n%s", second, want)
	}
	h.wantDeliveries("incident:web", "firing/success", "escalated/success")

	for range 3 {
		b.stillDown()
		h.advance(time.Minute)
	}
	h.restart()
	b.stillDown()
	h.advance(groupInterval)
	h.wantSent(2)
}

// 主控重启之前说的「不知道」，重启之后数据才回来：照样补，只补一次
func TestStillDown_AfterRestart(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	b := newBlindIncident(h)
	b.overdue(aiops.OverdueCannotTell)
	h.advance(groupWait)
	h.restart()
	b.stillDown()
	b.stillDown()
	h.advance(groupInterval)
	if last := h.wantSent(2)[1].subject; !strings.Contains(last, "数据回来了，还没好") || !strings.Contains(last, "，09:55 到 ") {
		t.Errorf("补的那一条还写得出哪一段看不到：%s", last)
	}
}

// 没说过「不知道好没好」的不多发：正常开立的、到点没恢复的；说过之后已经好了的只说好了
func TestStillDown_OnlyAfterCannotTell(t *testing.T) {
	for name, c := range map[string]struct {
		before func(*blindIncident)
		want   []string
	}{
		"到点没恢复":  {func(b *blindIncident) { b.overdue(aiops.OverdueStillDown) }, []string{"firing/success"}},
		"平常开立的":  {func(b *blindIncident) { b.happens(aiops.TransitionEscalated, nil) }, []string{"firing/success"}},
		"从没说过话的": {func(*blindIncident) {}, nil},
		"已经好了": {func(b *blindIncident) {
			b.overdue(aiops.OverdueCannotTell)
			b.h.advance(groupWait)
			b.recovered()
		}, []string{"firing/success", "resolved/success"}},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			h.addReceiver("值班频道")
			b := newBlindIncident(h)
			c.before(b)
			h.advance(groupWait)
			h.advance(groupInterval)
			b.stillDown()
			h.advance(groupWait)
			h.advance(groupInterval)
			h.wantDeliveries("incident:web", c.want...)
		})
	}
}

// 「不知道」还在分组里没发出去就确认了还坏着：只发一条，说确认了的
func TestStillDown_BeforeFirstIsSent(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	b := newBlindIncident(h)
	b.overdue(aiops.OverdueCannotTell)
	h.advance(10 * time.Second)
	b.stillDown()
	h.advance(groupWait)
	h.advance(groupInterval)
	if only := h.wantSent(1)[0].subject; !strings.HasPrefix(only, "[prod] 严重 · 入口 shop/web · 数据回来了，还没好") {
		t.Errorf("只发确认了的那一条：%s", only)
	}
}

// 只收「高」以上的接收人：「中 · 不知道」不发给他，确认还坏着的发
func TestStillDown_BelowThresholdBefore(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	h.setPolicy(func(p *database.NotifyPolicy) { p.MinSeverity = string(alert.SeverityHigh) })
	b := newBlindIncident(h)
	b.overdue(aiops.OverdueCannotTell)
	h.advance(groupWait)
	h.wantSent(0)
	h.advance(10 * time.Minute)
	b.stillDown()
	h.advance(groupWait)
	h.wantSent(1)
}

// 本来就是「中」的：严重度没变也要补这一条
func TestStillDown_SameSeverity(t *testing.T) {
	h := newHarness(t)
	h.addReceiver("值班频道")
	b := newBlindIncident(h)
	b.overdue(aiops.OverdueCannotTell)
	h.advance(groupWait)
	b.happens(aiops.TransitionStillDown, func(t *aiops.IncidentTransition) { t.Severity = "medium" })
	h.advance(groupInterval)
	h.wantDeliveries("incident:web", "firing/success", "firing/success")
}
