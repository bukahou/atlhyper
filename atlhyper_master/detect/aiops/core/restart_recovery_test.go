package core

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// recoveredBeforeRestart 重启前：建事件 →（可选）升级 → 在 recoveredAt 进入恢复观察，都落进同一个库
func recoveredBeforeRestart(t *testing.T, before *engine, recoveredAt time.Time, escalate bool) {
	t.Helper()
	ctx := context.Background()
	high, cleared := apiRisk(podRisk(podA, 0.75)), apiRisk(podRisk(podA, 0.05))
	created := apiChange(aiops.TransitionCreated, recoveredAt.Add(-30*time.Minute), high)
	created.FromState, created.ToState = aiops.StateHealthy, aiops.StateWarning
	before.OnTransition(ctx, created, high)
	if escalate {
		escalated := apiChange(aiops.TransitionEscalated, recoveredAt.Add(-25*time.Minute), high)
		escalated.FromState, escalated.ToState, escalated.ReachedIncident = aiops.StateWarning, aiops.StateIncident, true
		before.OnTransition(ctx, escalated, high)
	}
	recovered := apiChange(aiops.TransitionRecoveryStarted, recoveredAt, cleared)
	recovered.ToState, recovered.ReachedIncident = aiops.StateRecovery, escalate
	recovered.ClearedAt = recoveredAt.Add(-10 * time.Minute)
	before.OnTransition(ctx, recovered, cleared)
}

// restartedEngine 重启：同一个库、新的引擎与状态机，时钟由 clock 给
func restartedEngine(t *testing.T, incidentRepo database.AIOpsIncidentRepository, clock *time.Time) *engine {
	t.Helper()
	after := newIncidentEngine(incidentRepo)
	after.sm.SetClock(func() time.Time { return *clock })
	if err := after.reloadActiveIncidents(context.Background()); err != nil {
		t.Fatal(err)
	}
	if entry := after.sm.GetEntry("c1", apiSubject); entry == nil || entry.CurrentState != aiops.StateRecovery {
		t.Fatalf("恢复观察中的事件应恢复到状态机: %+v", entry)
	}
	return after
}

// 恢复观察中重启（可能多次）：观察期从库里记下的进入时刻接着算，满期按观察期满关闭；不从重启时刻重新数，
// 也不等同一对象再出问题才结束。升级过的 48 小时、没升级过的 6 小时
func TestRestartInRecovery_ClosesWhenObservationEnds(t *testing.T) {
	for _, tc := range []struct {
		name     string
		escalate bool
		period   time.Duration
	}{
		{"升级过", true, 48 * time.Hour},
		{"没升级过", false, 6 * time.Hour},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			incidentRepo := openIncidentRepo(t)
			recoveredAt := time.Date(2026, 12, 1, 6, 0, 0, 0, time.UTC)
			before := newIncidentEngine(incidentRepo)
			recoveredBeforeRestart(t, before, recoveredAt, tc.escalate)

			// 每小时发布一次：每次都换一个新的引擎从库里接
			clock := recoveredAt.Add(30 * time.Minute)
			current := restartedEngine(t, incidentRepo, &clock)
			for clock.Add(time.Hour).Before(recoveredAt.Add(tc.period)) {
				clock = clock.Add(time.Hour)
				current = restartedEngine(t, incidentRepo, &clock)
				current.sm.CheckRecoveryToStable(ctx)
			}

			clock = recoveredAt.Add(tc.period - time.Second)
			current.sm.CheckRecoveryToStable(ctx)
			if inc, err := incidentRepo.GetByID(ctx, "inc-1"); err != nil || inc.State != string(aiops.StateRecovery) || inc.ResolvedAt != nil {
				t.Fatalf("观察期差 1 秒没满，仍在恢复观察: %+v %v", inc, err)
			}

			clock = recoveredAt.Add(tc.period)
			current.sm.CheckRecoveryToStable(ctx)
			inc, err := incidentRepo.GetByID(ctx, "inc-1")
			if err != nil || inc.State != string(aiops.StateStable) || inc.ResolvedAt == nil || inc.CloseReason != aiops.CloseReasonRecovered {
				t.Fatalf("从进入恢复观察起满观察期应按观察期满关闭: %+v %v", inc, err)
			}
			if !inc.ResolvedAt.Equal(recoveredAt.Add(tc.period)) {
				t.Errorf("关闭时刻 = %v, want %v", inc.ResolvedAt, recoveredAt.Add(tc.period))
			}
		})
	}
}

// 恢复观察中重启、重启后第一眼就不健康：按现有的复发规则走——恢复不到 1 小时记这一起的复发，
// 恢复满 1 小时旧的一起结束、另开一起；判据用库里记下的进入恢复观察的时刻，不是重启时刻
func TestRestartInRecovery_UnhealthyFollowsRecurRule(t *testing.T) {
	for _, tc := range []struct {
		name       string
		restartAt  time.Duration // 进入恢复观察之后多久重启
		wantReopen bool
	}{
		{"恢复 30 分钟时重启：记复发", 30 * time.Minute, false},
		{"恢复 2 小时时重启：另开一起", 2 * time.Hour, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			incidentRepo := openIncidentRepo(t)
			recoveredAt := time.Date(2026, 12, 1, 6, 0, 0, 0, time.UTC)
			before := newIncidentEngine(incidentRepo)
			recoveredBeforeRestart(t, before, recoveredAt, true)

			clock := recoveredAt.Add(tc.restartAt)
			after := restartedEngine(t, incidentRepo, &clock)
			var got []aiops.IncidentTransition
			after.SubscribeTransitions(func(tr aiops.IncidentTransition) { got = append(got, tr) })

			high := apiRisk(podRisk(podA, 0.8))
			for i := 0; i <= 4; i++ { // 2 分钟（30 秒一轮）
				after.sm.Evaluate(ctx, "c1", map[string]*aiops.SubjectRisk{apiSubject: high})
				clock = clock.Add(30 * time.Second)
			}
			if len(got) == 0 {
				t.Fatal("重启后一直不健康，应有变化")
			}
			if tc.wantReopen {
				if got[0].Kind != aiops.TransitionClosed || got[0].IncidentID != "inc-1" || got[0].NextIncidentID == "" ||
					len(got) < 2 || got[1].Kind != aiops.TransitionCreated || got[1].PreviousIncidentID != "inc-1" {
					t.Fatalf("恢复满 1 小时：旧的一起结束、另开一起: %+v", got)
				}
				return
			}
			if got[0].Kind != aiops.TransitionRecurred || got[0].IncidentID != "inc-1" || got[0].Recurrence != 1 {
				t.Fatalf("恢复不到 1 小时：记这一起的复发: %+v", got)
			}
		})
	}
}
