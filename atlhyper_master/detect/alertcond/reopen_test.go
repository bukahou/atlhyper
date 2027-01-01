package alertcond

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// openThenRecover 条件（持续 5 分钟）开一起事件，再回到线内进入恢复观察；返回那起事件的编号
func openThenRecover(t *testing.T, h *harness) string {
	t.Helper()
	h.snaps.snap = snapWith(8)
	h.advance(0)
	h.advance(5 * time.Minute)
	if k := h.sink.kinds(); len(k) != 2 || k[0] != aiops.TransitionCreated {
		t.Fatalf("开事件：%v", k)
	}
	id := h.sink.transitions[0].IncidentID
	h.snaps.snap = snapWith(1)
	h.advance(30 * time.Second)
	h.advance(5 * time.Minute)
	if k := h.sink.kinds(); len(k) != 3 || k[2] != aiops.TransitionRecoveryStarted {
		t.Fatalf("进入恢复观察：%v", k)
	}
	return id
}

// 恢复后 30 分钟又过线够久：仍是同一起，记复发、次数加一，这一段的开始是这次过线的起点
func TestService_RetriggerWithinWindowRecurs(t *testing.T) {
	h := newHarness(t)
	if _, err := h.svc.Create(context.Background(), errorRateInput(300), "alice"); err != nil {
		t.Fatal(err)
	}
	id := openThenRecover(t, h)
	h.advance(25 * time.Minute)
	h.snaps.snap = snapWith(9)
	h.advance(30 * time.Second)
	start := h.clock
	h.advance(5 * time.Minute)
	k := h.sink.kinds()
	if len(k) != 5 || k[3] != aiops.TransitionRecurred || k[4] != aiops.TransitionEscalated {
		t.Fatalf("同一起复发：%v", k)
	}
	rec := h.sink.transitions[3]
	if rec.IncidentID != id || rec.Recurrence != 1 || !rec.EpisodeStartedAt.Equal(start) || rec.PreviousIncidentID != "" {
		t.Errorf("复发：%+v", rec)
	}
}

// 恢复后稳定满 60 分钟（这里 90 分钟）再过线：旧的一起收尾（关闭、指向后一起），另开一起（指向前一起、复发次数从 0 算）
func TestService_RetriggerAfterWindowOpensNewIncident(t *testing.T) {
	h := newHarness(t)
	if _, err := h.svc.Create(context.Background(), errorRateInput(300), "alice"); err != nil {
		t.Fatal(err)
	}
	old := openThenRecover(t, h)
	recoveredAt := h.clock
	h.advance(90 * time.Minute)
	h.snaps.snap = snapWith(9)
	h.advance(30 * time.Second)
	start := h.clock
	h.advance(5 * time.Minute)
	k := h.sink.kinds()
	if len(k) != 6 || k[3] != aiops.TransitionClosed || k[4] != aiops.TransitionCreated || k[5] != aiops.TransitionEscalated {
		t.Fatalf("旧的收尾、另开一起：%v", k)
	}
	closed, created := h.sink.transitions[3], h.sink.transitions[4]
	if closed.IncidentID != old || closed.NextIncidentID == "" || closed.NextIncidentID != created.IncidentID || closed.StableSeconds != int64(start.Sub(recoveredAt).Seconds()) {
		t.Errorf("旧的一起收尾：%+v", closed)
	}
	if created.IncidentID == old || created.PreviousIncidentID != old || created.Recurrence != 0 || !created.EpisodeStartedAt.Equal(start) {
		t.Errorf("新的一起：%+v", created)
	}
	if esc := h.sink.transitions[5]; esc.IncidentID != created.IncidentID || esc.PreviousIncidentID != old {
		t.Errorf("新的一起升级：%+v", esc)
	}
	if st := h.svc.states[h.progressRows(t)[0].ConditionID]; st.incidentID != created.IncidentID || st.recurrence != 0 || st.phase != phaseFiring {
		t.Errorf("进度接着管新的一起：%+v", st)
	}
}

// 恢复后停机超过容忍时间再重启：观察期从重启后重新算，但「恢复后稳定了多久」按库里事件真实的恢复时刻算
func TestService_RestartKeepsRecoveredAtForSplit(t *testing.T) {
	h := newHarness(t)
	c, err := h.svc.Create(context.Background(), errorRateInput(300), "alice")
	if err != nil {
		t.Fatal(err)
	}
	old := openThenRecover(t, h)
	opened, recovered := h.sink.transitions[0], h.sink.transitions[2]
	recoveredAt := h.clock
	h.sink.open = []*aiops.Incident{{ID: old, ClusterID: "c1", State: aiops.StateRecovery, Subject: opened.SubjectKey, Source: database.IncidentSourceCondition,
		ConditionID: c.ID, StartedAt: opened.EpisodeStartedAt, DurationS: int64(recovered.AnomalyEndedAt().Sub(opened.EpisodeStartedAt).Seconds())}}
	h.sink.recoveryStarted = map[string]time.Time{old: recoveredAt}

	h.restart(recoveredAt.Add(70 * time.Minute))
	h.snaps.snap = snapWith(9)
	h.advance(0)
	h.advance(5 * time.Minute)
	k := h.sink.kinds()
	if len(k) != 6 || k[3] != aiops.TransitionClosed || k[4] != aiops.TransitionCreated || h.sink.transitions[4].PreviousIncidentID != old {
		t.Fatalf("恢复 70 分钟后（中间停机）再过线：另开一起 %v", k)
	}
}

// 同一套判断：恢复后稳定满 IncidentRecurWithinSeconds 才另开
func TestSameIncidentAfterRecovery(t *testing.T) {
	at := time.Date(2026, 12, 7, 7, 10, 0, 0, time.UTC)
	within := time.Duration(model.IncidentRecurWithinSeconds) * time.Second
	cases := []struct {
		name  string
		start time.Time
		want  bool
	}{
		{"刚过一分钟", at.Add(time.Minute), true},
		{"差一秒", at.Add(within - time.Second), true},
		{"正好满", at.Add(within), false},
		{"四个小时后", at.Add(4 * time.Hour), false},
	}
	for _, c := range cases {
		if got := model.SameIncidentAfterRecovery(at, c.start); got != c.want {
			t.Errorf("%s：%v", c.name, got)
		}
	}
	if !model.SameIncidentAfterRecovery(time.Time{}, at) {
		t.Error("恢复时刻不知道：按同一起（不另开）")
	}
}

// 回放与实时同一个判断：恢复后隔久了再过线，回放里也是一次新的触发，并标明是另开的一起
func TestReplay_RetriggerAfterWindowIsNewIncident(t *testing.T) {
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	var pts []sample
	add := func(from, to time.Duration, v float64) {
		for d := from; d < to; d += time.Minute {
			pts = append(pts, sample{at: base.Add(d), value: v})
		}
	}
	add(0, 10*time.Minute, 9)                // 过线：开一起
	add(10*time.Minute, 30*time.Minute, 1)   // 回到线内：恢复观察
	add(30*time.Minute, 40*time.Minute, 9)   // 恢复后 15 分钟再过线：同一起复发
	add(40*time.Minute, 200*time.Minute, 1)  // 回到线内，稳定两个多小时
	add(200*time.Minute, 210*time.Minute, 9) // 再过线：另开一起
	add(210*time.Minute, 220*time.Minute, 1)
	_, fires := replayRun([][]sample{pts}, "service.error_rate", model.ConditionOpAbove, 5, 120)
	if len(fires) != 3 {
		t.Fatalf("三次触发：%+v", fires)
	}
	if !fires[0].newIncident || fires[1].newIncident || !fires[2].newIncident {
		t.Errorf("第 1、3 次是新的一起，第 2 次是复发：%+v", fires)
	}
}

// 回到线内时记下回落的时刻：异常的结束取它（与开始扣回「持续多久」对称），进入恢复观察仍在保持期满的这一刻
func TestService_RecoveryCarriesClearedAt(t *testing.T) {
	h := newHarness(t)
	if _, err := h.svc.Create(context.Background(), errorRateInput(300), "alice"); err != nil {
		t.Fatal(err)
	}
	openThenRecover(t, h)
	rec := h.sink.transitions[2]
	if !rec.At.Equal(h.clock) || !rec.AnomalyEndedAt().Equal(h.clock.Add(-clearHold)) {
		t.Errorf("结束应是回到线内的时刻 %v，实际 %v（进入恢复观察 %v）", h.clock.Add(-clearHold), rec.AnomalyEndedAt(), rec.At)
	}
}

// 重启后判「同一起还是另开」：从库里记的进入恢复观察的时刻算，不从异常结束（更早）算
func TestService_RestartRecurWindowFromRecoveryStart(t *testing.T) {
	h := newHarness(t)
	c, err := h.svc.Create(context.Background(), errorRateInput(300), "alice")
	if err != nil {
		t.Fatal(err)
	}
	old := openThenRecover(t, h)
	opened, recovered := h.sink.transitions[0], h.sink.transitions[2]
	recoveredAt := h.clock
	h.sink.open = []*aiops.Incident{{ID: old, ClusterID: "c1", State: aiops.StateRecovery, Subject: opened.SubjectKey, Source: database.IncidentSourceCondition,
		ConditionID: c.ID, StartedAt: opened.EpisodeStartedAt, DurationS: int64(recovered.AnomalyEndedAt().Sub(opened.EpisodeStartedAt).Seconds())}}
	h.sink.recoveryStarted = map[string]time.Time{old: recoveredAt}

	// 进入恢复观察 57 分钟后（异常结束 62 分钟后）再过线：还不满 60 分钟，记复发
	h.restart(recoveredAt.Add(57 * time.Minute))
	h.snaps.snap = snapWith(9)
	h.advance(0)
	h.advance(5 * time.Minute)
	k := h.sink.kinds()
	if len(k) != 5 || k[3] != aiops.TransitionRecurred || h.sink.transitions[3].IncidentID != old {
		t.Fatalf("应记成同一起的复发：%v", k)
	}
}
