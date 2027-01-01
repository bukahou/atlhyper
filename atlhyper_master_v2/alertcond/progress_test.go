package alertcond

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/severity"
	"AtlHyper/atlhyper_master/store/database"
)

// restart 模拟 Master 重启：同一个库、同一组事件，换一个新的服务实例并恢复进度（时钟拨到 at）
func (h *harness) restart(at time.Time) {
	h.clock = at
	h.svc = NewConditionService(h.db.AlertConditions, h.sink, h.snaps)
	h.svc.now = func() time.Time { return h.clock }
	h.svc.restore()
}

func (h *harness) progressRows(t *testing.T) []*database.AlertConditionProgress {
	t.Helper()
	rows, err := h.db.AlertConditions.ListProgress(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

// 「持续 5 分钟」过线 2 分钟时重启：重启后再过 3 分钟就开事件，不从零重新计
func TestService_RestartKeepsHoldTimer(t *testing.T) {
	h := newHarness(t)
	if _, err := h.svc.Create(context.Background(), errorRateInput(300), "alice"); err != nil {
		t.Fatal(err)
	}
	h.snaps.snap = snapWith(8)
	h.advance(0)
	h.advance(2 * time.Minute)
	if rows := h.progressRows(t); len(rows) != 1 || rows[0].Phase != "idle" || rows[0].BreachSince == nil {
		t.Fatalf("过线计时存进库：%+v", rows)
	}

	h.restart(h.clock.Add(30 * time.Second))
	h.advance(2 * time.Minute)
	if n := len(h.sink.kinds()); n != 0 {
		t.Fatalf("还没满 5 分钟：%v", h.sink.kinds())
	}
	h.advance(30 * time.Second) // 从第一次过线起正好 5 分钟
	if k := h.sink.kinds(); len(k) != 2 || k[0] != aiops.TransitionCreated {
		t.Fatalf("重启前的过线时间接着算：%v", k)
	}
}

// 停机太久：计时从重启后重新算（停机那段的读数不知道，不当作一直过线）
func TestService_LongOutageRestartsHoldTimer(t *testing.T) {
	h := newHarness(t)
	if _, err := h.svc.Create(context.Background(), errorRateInput(300), "alice"); err != nil {
		t.Fatal(err)
	}
	h.snaps.snap = snapWith(8)
	h.advance(0)
	h.advance(2 * time.Minute)

	h.restart(h.clock.Add(outageTolerance + time.Minute))
	h.advance(0)
	h.advance(4 * time.Minute)
	if n := len(h.sink.kinds()); n != 0 {
		t.Fatalf("停机超过容忍时间：从重启后重新计 %v", h.sink.kinds())
	}
	h.advance(time.Minute)
	if k := h.sink.kinds(); len(k) != 2 || k[0] != aiops.TransitionCreated {
		t.Fatalf("重新计满 5 分钟后开事件：%v", k)
	}
}

// 并进别的事件后重启：接着挂着，不再并一次（证据里的命中次数不因重启多 1）
func TestService_RestartKeepsAttachment(t *testing.T) {
	h := newHarness(t)
	if _, err := h.svc.Create(context.Background(), errorRateInput(0), "alice"); err != nil {
		t.Fatal(err)
	}
	h.sink.open = []*aiops.Incident{{ID: "inc-host", ClusterID: "c1", State: aiops.StateIncident, Subject: "shop/service/checkout", Severity: severity.Critical, Source: database.IncidentSourceDetected, StartedAt: h.clock}}
	h.snaps.snap = snapWith(8)
	h.advance(0)
	if k := h.sink.kinds(); len(k) != 1 || k[0] != aiops.TransitionConditionMatched {
		t.Fatalf("先并进去：%v", k)
	}

	h.restart(h.clock.Add(time.Minute))
	if st := h.svc.states[h.progressRows(t)[0].ConditionID]; st == nil || st.phase != phaseAttached || st.incidentID != "inc-host" {
		t.Fatalf("重启后接着挂在那起事件上：%+v", h.svc.states)
	}
	h.advance(30 * time.Second)
	h.advance(30 * time.Second)
	if n := len(h.sink.kinds()); n != 1 {
		t.Errorf("重启后不再并一次：%v", h.sink.kinds())
	}
}

// 条件自己开的事件：重启后接着管，回到线内的计时也接着算
func TestService_RestartKeepsFiringProgress(t *testing.T) {
	h := newHarness(t)
	c, err := h.svc.Create(context.Background(), errorRateInput(0), "alice")
	if err != nil {
		t.Fatal(err)
	}
	h.snaps.snap = snapWith(8)
	h.advance(0)
	own := h.sink.transitions[0].IncidentID
	h.sink.open = []*aiops.Incident{{ID: own, ClusterID: "c1", State: aiops.StateIncident, Source: database.IncidentSourceCondition, ConditionID: c.ID, StartedAt: h.clock}}
	h.snaps.snap = snapWith(1) // 回到线内
	h.advance(30 * time.Second)
	h.advance(3 * time.Minute)

	h.restart(h.clock.Add(30 * time.Second))
	h.advance(90 * time.Second) // 回到线内满 5 分钟
	k := h.sink.kinds()
	if len(k) != 3 || k[2] != aiops.TransitionRecoveryStarted || h.sink.transitions[2].IncidentID != own {
		t.Fatalf("回到线内的计时接着算，满 5 分钟进入恢复观察：%v", k)
	}
}

// 存着的是自己开的事件、但那起事件已经关了：不接着管
func TestService_RestoreSkipsClosedOwnIncident(t *testing.T) {
	h := newHarness(t)
	if _, err := h.svc.Create(context.Background(), errorRateInput(0), "alice"); err != nil {
		t.Fatal(err)
	}
	h.snaps.snap = snapWith(8)
	h.advance(0)
	h.sink.open = nil // 库里那起已经不在进行
	h.restart(h.clock.Add(time.Minute))
	if len(h.svc.states) != 0 {
		t.Errorf("那起事件已关：不接着管 %+v", h.svc.states)
	}
}

// 进度表只留还有进度的条件：回到线内、丢掉进度后表里也删掉
func TestService_ProgressRowsFollowStates(t *testing.T) {
	h := newHarness(t)
	if _, err := h.svc.Create(context.Background(), errorRateInput(300), "alice"); err != nil {
		t.Fatal(err)
	}
	h.snaps.snap = snapWith(8)
	h.advance(0)
	if n := len(h.progressRows(t)); n != 1 {
		t.Fatalf("过线计时中：1 行，实际 %d", n)
	}
	h.snaps.snap = snapWith(1)
	h.advance(30 * time.Second)
	if rows := h.progressRows(t); len(rows) != 0 {
		t.Errorf("回到线内、没有进度：表里删掉 %+v", rows)
	}
}

// 事件已经开了、进度却停在开事件之前（停机正好落在两步之间，或存进度失败）：重启后按库里没关闭的条件事件接着管，不另开一起
func TestService_RestoreAdoptsIncidentAheadOfProgress(t *testing.T) {
	h := newHarness(t)
	c, err := h.svc.Create(context.Background(), errorRateInput(60), "alice")
	if err != nil {
		t.Fatal(err)
	}
	h.snaps.snap = snapWith(8)
	h.advance(0) // 开始累计
	idle := h.progressRows(t)
	if len(idle) != 1 || idle[0].Phase != "idle" {
		t.Fatalf("累计中的进度：%+v", idle)
	}
	h.advance(60 * time.Second) // 满 60 秒，开事件
	own := h.sink.transitions[0].IncidentID
	h.sink.open = []*aiops.Incident{{ID: own, ClusterID: "c1", State: aiops.StateIncident, Subject: "shop/service/checkout",
		Source: database.IncidentSourceCondition, ConditionID: c.ID, StartedAt: h.clock}}
	if err := h.db.AlertConditions.ReplaceProgress(context.Background(), idle); err != nil { // 进度没存上：还是开事件之前那一份
		t.Fatal(err)
	}

	h.restart(h.clock.Add(30 * time.Second))
	if st := h.svc.states[c.ID]; st == nil || st.phase != phaseFiring || st.incidentID != own {
		t.Errorf("重启后接上库里那起事件：%+v", st)
	}
	h.advance(30 * time.Second)
	h.advance(30 * time.Second)
	created := 0
	for _, tr := range h.sink.transitions {
		if tr.Kind == aiops.TransitionCreated {
			created++
		}
	}
	if created != 1 {
		t.Errorf("只该有一起事件：%v", h.sink.kinds())
	}
}

// 进度说挂在别的事件上，库里却有这条条件自己开的、没关闭的事件（之后开的、进度没存上）：以库里的事件为准
func TestService_RestorePrefersOwnOpenIncidentOverAttachment(t *testing.T) {
	h := newHarness(t)
	c, err := h.svc.Create(context.Background(), errorRateInput(0), "alice")
	if err != nil {
		t.Fatal(err)
	}
	h.sink.open = []*aiops.Incident{{ID: "inc-host", ClusterID: "c1", State: aiops.StateIncident, Subject: "shop/service/checkout", Source: database.IncidentSourceDetected, StartedAt: h.clock}}
	h.snaps.snap = snapWith(8)
	h.advance(0) // 并进 inc-host
	h.sink.open = []*aiops.Incident{
		{ID: "inc-own", ClusterID: "c1", State: aiops.StateRecovery, Subject: "shop/service/checkout", Source: database.IncidentSourceCondition, ConditionID: c.ID, StartedAt: h.clock.Add(time.Minute)},
		{ID: "inc-host", ClusterID: "c1", State: aiops.StateStable, Subject: "shop/service/checkout", Source: database.IncidentSourceDetected, StartedAt: h.clock},
	}
	h.restart(h.clock.Add(2 * time.Minute))
	if st := h.svc.states[c.ID]; st == nil || st.phase != phaseRecovering || st.incidentID != "inc-own" {
		t.Fatalf("以库里自己开的那起为准：%+v", st)
	}
}

// 进度停在「事件进行中」，库里那起事件已进恢复观察（进入恢复观察已写、进度没存上）：重启后按恢复观察接着管，不再发一次进入恢复观察
func TestService_RestoreAlignsPhaseWithIncident(t *testing.T) {
	h := newHarness(t)
	c, err := h.svc.Create(context.Background(), errorRateInput(0), "alice")
	if err != nil {
		t.Fatal(err)
	}
	h.snaps.snap = snapWith(8)
	h.advance(0)
	own := h.sink.transitions[0].IncidentID
	h.sink.open = []*aiops.Incident{{ID: own, ClusterID: "c1", State: aiops.StateIncident, Subject: "shop/service/checkout", Source: database.IncidentSourceCondition, ConditionID: c.ID, StartedAt: h.clock}}
	h.snaps.snap = snapWith(1) // 回到线内
	h.advance(30 * time.Second)
	h.advance(4 * time.Minute)
	firing := h.progressRows(t)
	h.advance(time.Minute) // 回到线内满 5 分钟：进入恢复观察
	if k := h.sink.kinds(); k[len(k)-1] != aiops.TransitionRecoveryStarted {
		t.Fatalf("先进入恢复观察：%v", k)
	}
	h.sink.open[0].State = aiops.StateRecovery
	if err := h.db.AlertConditions.ReplaceProgress(context.Background(), firing); err != nil { // 进度没存上
		t.Fatal(err)
	}
	before := len(h.sink.transitions)

	h.restart(h.clock.Add(30 * time.Second))
	if st := h.svc.states[c.ID]; st == nil || st.phase != phaseRecovering || st.incidentID != own {
		t.Errorf("按库里那起事件的状态接着管：%+v", st)
	}
	h.advance(30 * time.Second)
	h.advance(5 * time.Minute)
	if extra := h.sink.kinds()[before:]; len(extra) != 0 {
		t.Errorf("不再发一次进入恢复观察：%v", extra)
	}
}
