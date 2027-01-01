package statemachine

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 事件中风险回落满 10 分钟进入恢复观察：结束时刻是风险降下去的那一刻（与开始扣回 2 分钟对称），不是保持期满的这一刻
func TestRecoveryEndsWhenRiskCleared_Incident(t *testing.T) {
	f := newFixture(t)
	f.openIncident(svc, 0.6)
	episodeStart := f.handler.last(t).EpisodeStartedAt

	f.clock.Advance(10 * time.Second)
	clearedAt := f.clock.Now()
	f.recover(svc, 10*time.Minute)

	got := f.handler.last(t)
	if got.Kind != aiops.TransitionRecoveryStarted {
		t.Fatalf("应进入恢复观察: %+v", got)
	}
	if !got.ClearedAt.Equal(clearedAt) || !got.AnomalyEndedAt().Equal(clearedAt) {
		t.Errorf("结束应取风险降下去的时刻 %v，实际 ClearedAt=%v AnomalyEndedAt=%v", clearedAt, got.ClearedAt, got.AnomalyEndedAt())
	}
	if !got.At.Equal(clearedAt.Add(10 * time.Minute)) {
		t.Errorf("进入恢复观察的时刻仍是保持期满的这一刻，实际 %v", got.At)
	}
	// 阳性对照：开始时刻与原来相同（条件开始满足的时刻，比开事件早 2 分钟）
	if !got.EpisodeStartedAt.Equal(episodeStart) || !episodeStart.Equal(testEpoch) {
		t.Errorf("开始时刻不应变: %v（开事件时 %v）", got.EpisodeStartedAt, episodeStart)
	}
}

// 警告风险回落满 5 分钟：同样取降下去的那一刻
func TestRecoveryEndsWhenRiskCleared_Warning(t *testing.T) {
	f := newFixture(t)
	f.openWarning(svc, 0.3)
	f.clock.Advance(30 * time.Second)
	clearedAt := f.clock.Now()
	f.recover(svc, 5*time.Minute)

	if got := f.handler.last(t); !got.AnomalyEndedAt().Equal(clearedAt) {
		t.Errorf("结束应为 %v，实际 %v", clearedAt, got.AnomalyEndedAt())
	}
}

// 保持期里风险又回升、再降：结束取最后一次降下去的时刻
func TestRecoveryEndsAtLastClear(t *testing.T) {
	f := newFixture(t)
	f.openIncident(svc, 0.6)

	f.hold(4*time.Minute, selfRisk(svc, 0.05)) // 第一次降下去，没满 10 分钟
	f.clock.Advance(10 * time.Second)
	f.evaluate(selfRisk(svc, 0.3)) // 回升到门槛以上（没到复发）：计时清零
	if f.state(svc) != aiops.StateIncident {
		t.Fatalf("回升后仍是事件中，实际 %s", f.state(svc))
	}
	f.clock.Advance(10 * time.Second)
	lastClear := f.clock.Now()
	f.recover(svc, 10*time.Minute)

	if got := f.handler.last(t); !got.AnomalyEndedAt().Equal(lastClear) {
		t.Errorf("结束应取最后一次降下去的 %v，实际 %v", lastClear, got.AnomalyEndedAt())
	}
}

// 对象删除进入恢复观察：结束取开始不在的那一刻
func TestRecoveryEndsWhenSubjectWentAway(t *testing.T) {
	f := newFixture(t)
	f.openIncident(svc, 0.6)
	f.clock.Advance(10 * time.Second)
	goneAt := f.clock.Now()
	f.hold(2*time.Minute, selfRisk(other, 0))

	got := f.handler.last(t)
	if got.Kind != aiops.TransitionRecoveryStarted || !got.SubjectGone {
		t.Fatalf("应因对象删除进入恢复观察: %+v", got)
	}
	if !got.AnomalyEndedAt().Equal(goneAt) {
		t.Errorf("结束应为开始不在的 %v，实际 %v", goneAt, got.AnomalyEndedAt())
	}
}

// 不知道回落时刻（零值、或晚于这次变化）时按这次变化的时刻
func TestAnomalyEndedAt_FallsBackToAt(t *testing.T) {
	at := testEpoch.Add(time.Hour)
	for name, cleared := range map[string]time.Time{"零值": {}, "晚于变化": at.Add(time.Second)} {
		tr := aiops.IncidentTransition{At: at, ClearedAt: cleared}
		if got := tr.AnomalyEndedAt(); !got.Equal(at) {
			t.Errorf("%s：应为 At，实际 %v", name, got)
		}
	}
}

// 风险回落、正在等保持期：给出回落的时刻与确认到期的时刻；回升后不再给；进入恢复观察后不再给
func TestClearingOf(t *testing.T) {
	f := newFixture(t)
	f.openIncident(svc, 0.6)
	id := f.handler.last(t).IncidentID
	if _, _, ok := f.sm.ClearingOf(testCluster, svc, id); ok {
		t.Fatal("风险还高时不在确认中")
	}

	clearedAt := f.clock.Now()
	f.hold(3*time.Minute, selfRisk(svc, 0.05))
	since, confirmAt, ok := f.sm.ClearingOf(testCluster, svc, id)
	if !ok || !since.Equal(clearedAt) || !confirmAt.Equal(clearedAt.Add(10*time.Minute)) {
		t.Errorf("事件中：回落于 %v、%v 到期，实际 %v %v %v", clearedAt, clearedAt.Add(10*time.Minute), since, confirmAt, ok)
	}
	if _, _, ok := f.sm.ClearingOf(testCluster, svc, "inc-other"); ok {
		t.Error("别的事件号不给")
	}

	f.clock.Advance(10 * time.Second)
	f.evaluate(selfRisk(svc, 0.3))
	if _, _, ok := f.sm.ClearingOf(testCluster, svc, id); ok {
		t.Error("回升后不在确认中")
	}

	f.recover(svc, 10*time.Minute)
	if _, _, ok := f.sm.ClearingOf(testCluster, svc, id); ok {
		t.Error("进入恢复观察后不在确认中")
	}
}

// 警告的保持期是 5 分钟
func TestClearingOf_WarningHold(t *testing.T) {
	f := newFixture(t)
	f.openWarning(svc, 0.3)
	id := f.handler.last(t).IncidentID
	clearedAt := f.clock.Now()
	f.hold(time.Minute, selfRisk(svc, 0.05))
	if _, confirmAt, ok := f.sm.ClearingOf(testCluster, svc, id); !ok || !confirmAt.Equal(clearedAt.Add(5*time.Minute)) {
		t.Errorf("警告：%v 到期，实际 %v %v", clearedAt.Add(5*time.Minute), confirmAt, ok)
	}
}
