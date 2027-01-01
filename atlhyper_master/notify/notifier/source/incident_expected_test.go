package source

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// 计划内的中断：开立、升级、升档、恢复、复发、关闭都不产生告警；同样的变化不带标记时照常
func TestIncidentAlert_ExpectedNeverNotifies(t *testing.T) {
	policy := database.DefaultNotifyPolicy()
	normal := 0
	for _, kind := range []aiops.TransitionKind{aiops.TransitionCreated, aiops.TransitionEscalated, aiops.TransitionSeverityRaised, aiops.TransitionRecoveryStarted, aiops.TransitionRecurred, aiops.TransitionClosed} {
		tr := transition(kind, func(t *aiops.IncidentTransition) { t.ReachedIncident = true })
		if _, ok := IncidentAlert(tr, policy); ok {
			normal++
		}
		tr.Expected = &aiops.ExpectedInterruption{Kind: aiops.ExpectedKindRollout, Label: "api", Until: sourceNow.Add(time.Minute)}
		if a, ok := IncidentAlert(tr, policy); ok {
			t.Errorf("%s：计划内的不通知，得到 %+v", kind, a)
		}
	}
	if normal < 4 {
		t.Errorf("对照：正常故障的这些变化照常通知，只有 %d 种", normal)
	}
}

// 转成正常故障：已到事件中的当新告警发一次，正文写明到点没恢复；只到警告的不发（与平时一样升级时才发）
func TestIncidentAlert_ExpectedOverdue(t *testing.T) {
	policy := database.DefaultNotifyPolicy()
	overdue := func(to aiops.EntityState) aiops.IncidentTransition {
		return transition(aiops.TransitionExpectedOverdue, func(t *aiops.IncidentTransition) {
			t.FromState, t.ToState, t.ReachedIncident = to, to, to == aiops.StateIncident
			t.Overdue = &aiops.ExpectedOverdueDetail{Kind: aiops.ExpectedKindRollout, Label: "api", Reason: aiops.OverdueStillDown}
			t.Detector = &aiops.DetectorTrigger{Key: "probe_unreachable", Target: "shop.example.com", Value: 9}
		})
	}
	a, ok := IncidentAlert(overdue(aiops.StateIncident), policy)
	if !ok || a.Status != alert.StatusFiring || a.Kind != alert.KindFiring {
		t.Fatalf("当新告警发：%v %+v", ok, a)
	}
	for _, want := range []string{"从外面打不开，连着", "发布 api 完成 2 分钟了还没好", "shop.example.com"} {
		if !strings.Contains(a.Summary, want) {
			t.Errorf("正文要有「%s」：%s", want, a.Summary)
		}
	}
	if _, ok := IncidentAlert(overdue(aiops.StateWarning), policy); ok {
		t.Error("只到警告的不发，升级时才发")
	}
}
