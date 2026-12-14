package core

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
)

// 复发写到一半时存储卡住（写入进了重试队列、还在退避期内），随后存储恢复、主控停机：停机前的那次刷新真的去写，
// 复发的次数、状态、复发时间线一起写成（不因为还在退避期就直接丢掉）
func TestStop_FlushesPendingWritesWithinBackoff(t *testing.T) {
	f := newRestoreFixture(t)
	e, err := f.start(t, f.db.AIOpsIncident)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	cleared := apiRisk(podRisk(podA, 0.05))
	recovered := apiChange(aiops.TransitionRecoveryStarted, f.clock, cleared)
	recovered.FromState, recovered.ToState = aiops.StateWarning, aiops.StateRecovery
	e.OnTransition(ctx, recovered, cleared)

	if _, err := f.db.Conn.Exec(`CREATE TRIGGER lock_state_update BEFORE UPDATE OF state ON aiops_incidents
		WHEN NEW.state = 'warning' BEGIN SELECT RAISE(ABORT, 'database is locked'); END`); err != nil {
		t.Fatal(err)
	}
	high := apiRisk(podRisk(podA, 0.3))
	recurred := apiChange(aiops.TransitionRecurred, f.clock.Add(time.Minute), high)
	recurred.FromState, recurred.ToState, recurred.Recurrence = aiops.StateRecovery, aiops.StateWarning, 1
	e.OnTransition(ctx, recurred, high)
	if _, err := f.db.Conn.Exec(`DROP TRIGGER lock_state_update`); err != nil {
		t.Fatal(err)
	}

	if err := e.Stop(); err != nil {
		t.Fatal(err)
	}
	inc, err := f.db.AIOpsIncident.GetByID(ctx, "inc-1")
	if err != nil {
		t.Fatal(err)
	}
	timeline, err := f.db.AIOpsIncident.GetTimeline(ctx, "inc-1")
	if err != nil {
		t.Fatal(err)
	}
	lines := 0
	for _, entry := range timeline {
		if entry.EventType == aiops.TimelineRecurrence {
			lines++
		}
	}
	if inc.Recurrence != 1 || inc.State != string(aiops.StateWarning) || lines != 1 {
		t.Fatalf("停机前补写复发：次数 %d、状态 %s、复发时间线 %d 条", inc.Recurrence, inc.State, lines)
	}
}
