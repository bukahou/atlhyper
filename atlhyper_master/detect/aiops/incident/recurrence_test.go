package incident

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
	"AtlHyper/atlhyper_master/store/recurjournal"
)

// openJournal 测试临时目录里的复发日志库，测试结束时关闭
func openJournal(t *testing.T) *recurjournal.Journal {
	t.Helper()
	j, err := recurjournal.OpenRecurrenceJournal(filepath.Join(t.TempDir(), recurjournal.FileName))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = j.Close() })
	return j
}

func pendingRows(t *testing.T, j database.RecurrenceJournal) []database.PendingRecurrence {
	t.Helper()
	rows, err := j.ListPending(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

// spyJournal 数一下记了几行；recordErr 非 nil 时记不进
type spyJournal struct {
	database.RecurrenceJournal
	mu        sync.Mutex
	recorded  int
	recordErr error
}

func (j *spyJournal) RecordPending(ctx context.Context, p database.PendingRecurrence) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.recordErr != nil {
		return j.recordErr
	}
	j.recorded++
	return j.RecurrenceJournal.RecordPending(ctx, p)
}

// recurOnce 恢复观察中的 inc-1 复发一次（这一段从复发前 1 分钟开始出问题）
func recurOnce(s *Store) {
	high := workloadRisk(podRisk(podA, 0.7))
	at := transitionEpoch.Add(40 * time.Minute)
	s.ApplyTransition(context.Background(), change(aiops.TransitionRecurred, at, high, func(tr *aiops.IncidentTransition) {
		tr.Recurrence, tr.EpisodeStartedAt = 1, at.Add(-time.Minute)
	}), high)
}

// 没堵：复发写进主库之前记进复发日志，写成之后删掉
func TestRecurrence_JournalClearedAfterWrite(t *testing.T) {
	s, r, _ := openSQLiteStoreWithConn(t)
	spy := &spyJournal{RecurrenceJournal: openJournal(t)}
	s.WithRecurrenceJournal(spy)
	recoveredIncident(t, s)

	recurOnce(s)
	if spy.recorded != 1 {
		t.Fatalf("复发先记进复发日志: 记了 %d 行", spy.recorded)
	}
	if rows := pendingRows(t, spy); len(rows) != 0 {
		t.Fatalf("写成之后删掉: 剩 %+v", rows)
	}
	if n, state, lines := recurState(t, r); n != 1 || state != string(aiops.StateWarning) || lines != 1 {
		t.Fatalf("1 / warning / 1：%d / %s / %d", n, state, lines)
	}
}

// 堵着：日志行留着（带补写要的全部内容）；放开、过了退避补上之后删掉
func TestRecurrence_JournalKeptWhileBlocked(t *testing.T) {
	s, r, conn := openSQLiteStoreWithConn(t)
	clock := transitionEpoch.Add(time.Hour)
	s.now = func() time.Time { return clock }
	j := openJournal(t)
	s.WithRecurrenceJournal(j)
	recoveredIncident(t, s)

	release := lockStateUpdate(t, conn)
	recurOnce(s)
	rows := pendingRows(t, j)
	wantAt := transitionEpoch.Add(39 * time.Minute)
	if len(rows) != 1 || rows[0].IncidentID != "inc-1" || !rows[0].RecurredAt.Equal(wantAt) ||
		rows[0].State != string(aiops.StateWarning) || rows[0].EventType != aiops.TimelineRecurrence || rows[0].EntityKey != podA ||
		rows[0].Detail == "" || !rows[0].JournaledAt.Equal(clock) {
		t.Fatalf("堵着时日志行留着、时刻是这一段开始出问题的时刻: %+v", rows)
	}
	release()
	clock = clock.Add(retryBackoff)
	s.FlushPending(context.Background())
	if rows := pendingRows(t, j); len(rows) != 0 {
		t.Fatalf("补上之后删掉: 剩 %+v", rows)
	}
	if n, state, lines := recurState(t, r); n != 1 || state != string(aiops.StateWarning) || lines != 1 {
		t.Fatalf("1 / warning / 1：%d / %s / %d", n, state, lines)
	}
}

// 同一次复发投递两次（事件没关闭）：只记一次，不当成失败
func TestRecurrence_SameRecurrenceTwiceRecordedOnce(t *testing.T) {
	s, r, _ := openSQLiteStoreWithConn(t)
	s.WithRecurrenceJournal(openJournal(t))
	recoveredIncident(t, s)

	recurOnce(s)
	recurOnce(s)
	if n := s.PendingWrites(); n != 0 {
		t.Fatalf("积压 %d", n)
	}
	if n, state, lines := recurState(t, r); n != 1 || state != string(aiops.StateWarning) || lines != 1 {
		t.Fatalf("1 / warning / 1：%d / %s / %d", n, state, lines)
	}
}

// 复发日志记不进（或没接）：与没有日志时一样，复发照常排进队列、写进主库
func TestRecurrence_JournalUnavailableKeepsQueueing(t *testing.T) {
	for _, tc := range []struct {
		name    string
		journal func(t *testing.T) database.RecurrenceJournal
	}{
		{"没接复发日志", func(*testing.T) database.RecurrenceJournal { return nil }},
		{"复发日志记不进", func(t *testing.T) database.RecurrenceJournal {
			return &spyJournal{RecurrenceJournal: openJournal(t), recordErr: errors.New("disk I/O error")}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, r, conn := openSQLiteStoreWithConn(t)
			clock := transitionEpoch.Add(time.Hour)
			s.now = func() time.Time { return clock }
			s.WithRecurrenceJournal(tc.journal(t))
			recoveredIncident(t, s)

			release := lockStateUpdate(t, conn)
			recurOnce(s)
			if s.PendingWrites() == 0 {
				t.Fatal("堵着时照常留在队列里")
			}
			release()
			clock = clock.Add(retryBackoff)
			s.FlushPending(context.Background())
			if n, state, lines := recurState(t, r); n != 1 || state != string(aiops.StateWarning) || lines != 1 {
				t.Fatalf("放开后照常写成 1 / warning / 1：%d / %s / %d", n, state, lines)
			}
		})
	}
}

// 重放的结果分三种：补写、已写过、没补（已关闭）；每行都删掉，再重放一次什么都不做
func TestReplayRecurrenceJournal_Outcomes(t *testing.T) {
	ctx := context.Background()
	s, r, _ := openSQLiteStoreWithConn(t)
	j := openJournal(t)
	s.WithRecurrenceJournal(j)
	recoveredIncident(t, s)

	at := transitionEpoch.Add(39 * time.Minute)
	pending := func(id string, recurredAt time.Time) database.PendingRecurrence {
		return database.PendingRecurrence{IncidentID: id, RecurredAt: recurredAt, State: string(aiops.StateWarning),
			EventType: aiops.TimelineRecurrence, EntityKey: podA, Detail: "复发 (风险 70)", JournaledAt: at}
	}
	for _, p := range []database.PendingRecurrence{
		pending("inc-1", at),                      // 主库里已经写过（停机前写成、日志没删）
		pending("inc-1", at),                      // 同一行记两次：只留一行
		pending("inc-gone", at),                   // 没有这起事件：不补
		pending("inc-1", at.Add(-20*time.Minute)), // 同一起事件另一次复发（时刻不同）：主库没有，补写
	} {
		if err := j.RecordPending(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.RecordRecurrence(ctx, "inc-1", string(aiops.StateWarning), &database.AIOpsIncidentTimeline{
		IncidentID: "inc-1", Timestamp: at, EventType: aiops.TimelineRecurrence, EntityKey: podA, Detail: "复发"}); err != nil {
		t.Fatal(err)
	}

	report, err := s.ReplayRecurrenceJournal(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if report != (RecurrenceReplay{Applied: 1, AlreadyRecorded: 1, Abandoned: 1}) {
		t.Fatalf("补写 1、已写过 1、没补 1：%+v", report)
	}
	if rows := pendingRows(t, j); len(rows) != 0 {
		t.Fatalf("每行都删掉: 剩 %+v", rows)
	}
	if n, state, lines := recurState(t, r); n != 2 || state != string(aiops.StateWarning) || lines != 2 {
		t.Fatalf("两次复发各一次 2 / warning / 2：%d / %s / %d", n, state, lines)
	}
	again, err := s.ReplayRecurrenceJournal(ctx)
	if err != nil || again != (RecurrenceReplay{}) {
		t.Fatalf("再重放一次什么都不做: %+v %v", again, err)
	}
}

// 多个事件同时复发、同时有人补写积压和读积压：每起各记一次，日志清空（-race 下跑）
func TestRecurrence_ConcurrentRecurrencesJournaled(t *testing.T) {
	s, r, _ := openSQLiteStoreWithConn(t)
	j := openJournal(t)
	s.WithRecurrenceJournal(j)
	ctx := context.Background()
	const incidents = 8
	high, low := workloadRisk(podRisk(podA, 0.7)), workloadRisk(podRisk(podA, 0.05))
	idOf := func(i int) func(*aiops.IncidentTransition) {
		return func(tr *aiops.IncidentTransition) { tr.IncidentID = fmt.Sprintf("inc-%d", i) }
	}
	for i := 0; i < incidents; i++ {
		s.ApplyTransition(ctx, change(aiops.TransitionCreated, transitionEpoch, high, idOf(i)), high)
		s.ApplyTransition(ctx, change(aiops.TransitionRecoveryStarted, transitionEpoch.Add(30*time.Minute), low, idOf(i)), nil)
	}

	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < incidents; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			at := transitionEpoch.Add(40 * time.Minute)
			s.ApplyTransition(ctx, change(aiops.TransitionRecurred, at, high, idOf(i), func(tr *aiops.IncidentTransition) {
				tr.Recurrence, tr.EpisodeStartedAt = 1, at.Add(-time.Minute)
			}), high)
		}(i)
	}
	done := make(chan struct{})
	var readers sync.WaitGroup
	readers.Add(1)
	go func() {
		defer readers.Done()
		<-start
		for {
			select {
			case <-done:
				return
			default:
				s.FlushPending(ctx)
				_ = s.BacklogAge()
			}
		}
	}()
	close(start)
	wg.Wait()
	close(done)
	readers.Wait()

	if rows := pendingRows(t, j); len(rows) != 0 {
		t.Fatalf("都写成之后日志清空: 剩 %d 行", len(rows))
	}
	for i := 0; i < incidents; i++ {
		inc, err := r.GetByID(ctx, fmt.Sprintf("inc-%d", i))
		if err != nil || inc == nil || inc.Recurrence != 1 || inc.State != string(aiops.StateWarning) {
			t.Fatalf("inc-%d 复发一次: %+v %v", i, inc, err)
		}
	}
}

// 主库的写锁被另一个连接真的占着（BEGIN IMMEDIATE）：复发日志是另一个文件、另一把锁，照样当场记得进
func TestRecurrenceJournal_WritableWhileMainDBLocked(t *testing.T) {
	ctx := context.Background()
	_, _, conn := openSQLiteStoreWithConn(t)
	sqlitetest.OnlySQLite(t, conn) // 一个文件只有一把写锁，才要把复发日志另放一个文件
	holder, err := conn.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close()
	if _, err := holder.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = holder.ExecContext(ctx, "ROLLBACK") }()

	j := openJournal(t)
	quick, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if err := j.RecordPending(quick, database.PendingRecurrence{IncidentID: "inc-1", RecurredAt: transitionEpoch,
		State: string(aiops.StateWarning), EventType: aiops.TimelineRecurrence, JournaledAt: transitionEpoch}); err != nil {
		t.Fatalf("主库被锁时复发日志照样记得进: %v", err)
	}
	// 阳性对照：主库这时确实写不进（另开一个不带忙等的连接，当场报忙）
	var seq int
	var name, path string
	if err := conn.QueryRowContext(ctx, "PRAGMA database_list").Scan(&seq, &name, &path); err != nil {
		t.Fatal(err)
	}
	other, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if _, err := other.ExecContext(ctx, "BEGIN IMMEDIATE"); !database.IsTransientWriteError(err) {
		t.Fatalf("对照：主库的写锁应被占着: %v", err)
	}
}
