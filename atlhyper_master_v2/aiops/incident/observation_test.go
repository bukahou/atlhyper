package incident

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 恢复观察中的事件：详情带观察期与预计关闭时刻（进入恢复观察 + 观察期）；升级过的 48 小时、只到过警告的 6 小时
func TestGetIncident_ObservationWhileRecovering(t *testing.T) {
	for _, tc := range []struct {
		name      string
		escalated bool
		period    time.Duration
	}{{"升级过", true, 48 * time.Hour}, {"只到过警告", false, 6 * time.Hour}} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := openSQLiteStore(t)
			ctx := context.Background()
			risk := workloadRisk(podRisk(podA, 0.6))
			s.ApplyTransition(ctx, change(aiops.TransitionCreated, transitionEpoch, risk), risk)
			if tc.escalated {
				s.ApplyTransition(ctx, change(aiops.TransitionEscalated, transitionEpoch.Add(5*time.Minute), risk), risk)
			}
			recovered := transitionEpoch.Add(30 * time.Minute)
			s.ApplyTransition(ctx, change(aiops.TransitionRecoveryStarted, recovered, risk), risk)
			s.FlushPending(ctx)
			obs := loadDetail(t, s).Observation
			if obs == nil || obs.PeriodSeconds != int64(tc.period/time.Second) {
				t.Fatalf("观察期 %v：%+v", tc.period, obs)
			}
			if obs.Since == nil || !obs.Since.Equal(recovered) || obs.CloseAt == nil || !obs.CloseAt.Equal(recovered.Add(tc.period)) {
				t.Errorf("从 %v 起、到 %v 关闭：%+v", recovered, recovered.Add(tc.period), obs)
			}
		})
	}
}

// 计划内的中断不另外观察：预计关闭 = 确认恢复那一刻；维护时段里的最早到时段结束。转成正常故障后照平时的观察期
func TestObservationOf_Expected(t *testing.T) {
	recovered, end := transitionEpoch.Add(8*time.Minute), transitionEpoch.Add(20*time.Minute)
	for _, c := range []struct {
		name    string
		kind    string
		until   time.Time
		overdue *time.Time
		closeAt time.Time
	}{
		{"时段里恢复，等到结束", aiops.ExpectedKindWindow, end, nil, end},
		{"时段结束后才恢复", aiops.ExpectedKindWindow, recovered.Add(-time.Minute), nil, recovered},
		{"发布的，确认恢复就关", aiops.ExpectedKindRollout, end, nil, recovered},
		{"转成正常故障的", aiops.ExpectedKindWindow, end, &end, recovered.Add(aiops.ObservationEscalated)},
	} {
		inc := aiops.Incident{State: aiops.StateRecovery, Source: "detector", Expected: &aiops.IncidentExpected{Kind: c.kind, Until: c.until, OverdueAt: c.overdue}}
		obs := aiops.ObservationOf(inc, recovered, true)
		if obs == nil || obs.CloseAt == nil || !obs.CloseAt.Equal(c.closeAt) {
			t.Errorf("%s：预计 %v 关闭，要 %v", c.name, obs.CloseAt, c.closeAt)
		}
	}
}

// 对照：还在异常中、已关闭的不给
func TestGetIncident_NoObservationOutsideRecovery(t *testing.T) {
	s, _ := openSQLiteStore(t)
	ctx := context.Background()
	risk := workloadRisk(podRisk(podA, 0.6))
	s.ApplyTransition(ctx, change(aiops.TransitionCreated, transitionEpoch, risk), risk)
	s.FlushPending(ctx)
	if obs := loadDetail(t, s).Observation; obs != nil {
		t.Errorf("进行中不给观察期：%+v", obs)
	}
}

// 观察期的规则只在一处：状态机与告警条件用的就是 aiops 里的两个数
func TestObservationPeriodOf(t *testing.T) {
	if aiops.ObservationPeriodOf("detected", false, false) != 6*time.Hour || aiops.ObservationPeriodOf("detected", true, false) != 48*time.Hour ||
		aiops.ObservationPeriodOf("condition", false, false) != 48*time.Hour || aiops.ObservationPeriodOf("detector", false, false) != 48*time.Hour || aiops.ObservationPeriodOf("detector", true, true) != 0 {
		t.Error("观察期规则与原来不同")
	}
}
