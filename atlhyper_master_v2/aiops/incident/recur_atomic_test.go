package incident

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/database/repo"
	"AtlHyper/atlhyper_master_v2/database/sqlite"
)

// openSQLiteStoreWithConn 同 openSQLiteStore，另外交出库连接（测试在库里装触发器模拟写到一半时卡住）
func openSQLiteStoreWithConn(t *testing.T) (*Store, database.AIOpsIncidentRepository, *sql.DB) {
	t.Helper()
	db, err := database.NewDatabase(database.Config{Type: "sqlite", Path: filepath.Join(t.TempDir(), "t.db")}, sqlite.NewDialect())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Conn.Close() })
	repo.Init(db, sqlite.NewDialect())
	return NewStore(db.AIOpsIncident), db.AIOpsIncident, db.Conn
}

// lockStateUpdate 之后把事件状态改成 warning 的那一句报「库被锁」（暂时性失败）；返回解除的函数
func lockStateUpdate(t *testing.T, conn *sql.DB) (release func()) {
	t.Helper()
	_, err := conn.Exec(`CREATE TRIGGER lock_state_update BEFORE UPDATE OF state ON aiops_incidents
		WHEN NEW.state = 'warning' BEGIN SELECT RAISE(ABORT, 'database is locked'); END`)
	if err != nil {
		t.Fatal(err)
	}
	return func() {
		if _, err := conn.Exec(`DROP TRIGGER lock_state_update`); err != nil {
			t.Fatal(err)
		}
	}
}

// recoveredIncident 一起升级过、已进入恢复观察的事件（都写进库）
func recoveredIncident(t *testing.T, s *Store) {
	t.Helper()
	ctx := context.Background()
	high, low := workloadRisk(podRisk(podA, 0.7)), workloadRisk(podRisk(podA, 0.05))
	s.ApplyTransition(ctx, change(aiops.TransitionCreated, transitionEpoch, high), high)
	s.ApplyTransition(ctx, change(aiops.TransitionEscalated, transitionEpoch.Add(5*time.Minute), high), high)
	s.ApplyTransition(ctx, change(aiops.TransitionRecoveryStarted, transitionEpoch.Add(30*time.Minute), low), nil)
	if n := s.PendingWrites(); n != 0 {
		t.Fatalf("准备阶段都写进库，积压 %d", n)
	}
}

// recurState 库里这起事件的复发次数、状态与复发时间线条数
func recurState(t *testing.T, r database.AIOpsIncidentRepository) (recurrence int, state string, recurLines int) {
	t.Helper()
	ctx := context.Background()
	inc, err := r.GetByID(ctx, "inc-1")
	if err != nil || inc == nil {
		t.Fatalf("读事件: %v", err)
	}
	timeline, err := r.GetTimeline(ctx, "inc-1")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range timeline {
		if e.EventType == aiops.TimelineRecurrence {
			recurLines++
		}
	}
	return inc.Recurrence, inc.State, recurLines
}

// 复发写到一半时存储卡住、之后进程退出（积压的写入只在内存里，丢了）：重开库后复发次数、状态、复发时间线要么都写成、要么都没写，
// 不出现「次数加了、状态还是恢复观察」
func TestRecurred_PartialWriteNotLeftAfterExit(t *testing.T) {
	s, r, conn := openSQLiteStoreWithConn(t)
	recoveredIncident(t, s)

	release := lockStateUpdate(t, conn)
	high := workloadRisk(podRisk(podA, 0.7))
	s.ApplyTransition(context.Background(), change(aiops.TransitionRecurred, transitionEpoch.Add(40*time.Minute), high,
		func(tr *aiops.IncidentTransition) { tr.Recurrence = 1 }), high)
	if s.PendingWrites() == 0 {
		t.Fatal("存储卡住时复发的写入应留在重试队列里（没卡住就测不到写到一半）")
	}
	release()

	// 进程退出：积压的写入随内存丢掉，直接读库
	recurrence, state, lines := recurState(t, r)
	written := recurrence == 1 && state == string(aiops.StateWarning) && lines == 1
	untouched := recurrence == 0 && state == string(aiops.StateRecovery) && lines == 0
	if !written && !untouched {
		t.Fatalf("复发只写进了一部分：次数 %d、状态 %s、复发时间线 %d 条", recurrence, state, lines)
	}
}

// 对照：存储卡住之后恢复，过了退避时间再刷新：复发的几处一起写成，顺序与平时一样（次数 1、事件中之前的警告、一条复发时间线）
func TestRecurred_RetriedAfterBackoffWritesAll(t *testing.T) {
	s, r, conn := openSQLiteStoreWithConn(t)
	clock := transitionEpoch.Add(time.Hour)
	s.now = func() time.Time { return clock }
	recoveredIncident(t, s)

	release := lockStateUpdate(t, conn)
	high := workloadRisk(podRisk(podA, 0.7))
	s.ApplyTransition(context.Background(), change(aiops.TransitionRecurred, transitionEpoch.Add(40*time.Minute), high,
		func(tr *aiops.IncidentTransition) { tr.Recurrence = 1 }), high)
	if s.PendingWrites() == 0 {
		t.Fatal("存储卡住时复发的写入应留在重试队列里")
	}
	release()
	clock = clock.Add(retryBackoff)
	s.FlushPending(context.Background())
	if n := s.PendingWrites(); n != 0 {
		t.Fatalf("退避之后补上，积压 %d", n)
	}
	if recurrence, state, lines := recurState(t, r); recurrence != 1 || state != string(aiops.StateWarning) || lines != 1 {
		t.Fatalf("复发一起写成：次数 %d、状态 %s、复发时间线 %d 条", recurrence, state, lines)
	}
}
