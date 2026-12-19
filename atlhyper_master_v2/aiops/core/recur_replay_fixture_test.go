package core

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/database/repo"
	"AtlHyper/atlhyper_master_v2/database/sqlite"
	"AtlHyper/atlhyper_master_v2/database/sqlite/recurjournal"
	"AtlHyper/atlhyper_master_v2/database/sqlite/sqlitetest"
)

// recurRestartFixture 一起升级过、已进入恢复观察的事件（都写进了库）；之后复发，主控停机、同一个数据目录再启动
type recurRestartFixture struct {
	db          *database.DB
	journalPath string // 复发日志库：每次启动打开、停止时关闭（与主控一样）
	clock       time.Time

	// 可选：换掉这次启动用的事件仓库、复发日志（测试读写失败）
	wrapRepo    func(database.AIOpsIncidentRepository) database.AIOpsIncidentRepository
	wrapJournal func(database.RecurrenceJournal) database.RecurrenceJournal
	// retried 启动时每次重试之前调用（第几次）
	retried func(attempt int)
	journal database.RecurrenceJournal

	mu        sync.Mutex
	published []aiops.IncidentTransition // 当前这个引擎发给订阅者的变化
}

func newRecurRestartFixture(t *testing.T) *recurRestartFixture {
	t.Helper()
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	f := &recurRestartFixture{db: db, journalPath: filepath.Join(t.TempDir(), recurjournal.FileName),
		clock: time.Date(2026, 12, 1, 6, 0, 0, 0, time.UTC)}

	e := f.boot(t)
	ctx := context.Background()
	high, low := apiRisk(podRisk(podA, 0.7)), apiRisk(podRisk(podA, 0.05))
	e.OnTransition(ctx, apiChange(aiops.TransitionCreated, f.clock.Add(-40*time.Minute), high), high)
	e.OnTransition(ctx, apiChange(aiops.TransitionEscalated, f.clock.Add(-35*time.Minute), high), high)
	e.OnTransition(ctx, apiChange(aiops.TransitionRecoveryStarted, f.clock.Add(-10*time.Minute), low), nil)
	if n := e.incidentStore.PendingWrites(); n != 0 {
		t.Fatalf("准备阶段都写进库，积压 %d", n)
	}
	f.stop(t, e)
	return f
}

// boot 同一个数据目录装一个完整的引擎并启动（第一次启动或重启）；之后发给订阅者的变化记在 published
func (f *recurRestartFixture) boot(t *testing.T) *engine {
	t.Helper()
	e, err := f.tryBoot(t)
	if err != nil {
		t.Fatalf("启动: %v", err)
	}
	return e
}

// tryBoot 同 boot，交出 Start 的结果（启动失败时已停掉、关了日志库）
func (f *recurRestartFixture) tryBoot(t *testing.T) (*engine, error) {
	t.Helper()
	journal, err := recurjournal.OpenRecurrenceJournal(f.journalPath)
	if err != nil {
		t.Fatalf("打开复发日志库: %v", err)
	}
	f.journal = journal
	var incidentRepo database.AIOpsIncidentRepository = f.db.AIOpsIncident
	if f.wrapRepo != nil {
		incidentRepo = f.wrapRepo(incidentRepo)
	}
	var j database.RecurrenceJournal = journal
	if f.wrapJournal != nil {
		j = f.wrapJournal(j)
	}
	e := NewEngine(EngineConfig{GraphRepo: f.db.AIOpsGraph, BaselineRepo: f.db.AIOpsBaseline, IncidentRepo: incidentRepo,
		RecurrenceJournal: j}).(*engine)
	e.sm.SetClock(func() time.Time { return f.clock })
	attempts := 0
	e.retrySleep = func(context.Context, time.Duration) error {
		attempts++
		if f.retried != nil {
			f.retried(attempts)
		}
		return nil
	}
	f.mu.Lock()
	f.published = nil
	f.mu.Unlock()
	e.SubscribeTransitions(func(tr aiops.IncidentTransition) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.published = append(f.published, tr)
	})
	if err := e.Start(context.Background()); err != nil {
		_ = e.Stop()
		_ = journal.Close()
		return nil, err
	}
	return e, nil
}

func (f *recurRestartFixture) stop(t *testing.T, e *engine) {
	t.Helper()
	if err := e.Stop(); err != nil {
		t.Fatalf("停止: %v", err)
	}
	if err := f.journal.Close(); err != nil {
		t.Fatalf("关闭复发日志库: %v", err)
	}
}

// journalRows 复发日志里剩下几行（停着的时候读）
func (f *recurRestartFixture) journalRows(t *testing.T) int {
	t.Helper()
	j, err := recurjournal.OpenRecurrenceJournal(f.journalPath)
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	rows, err := j.ListPending(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return len(rows)
}

func (f *recurRestartFixture) publishedKinds() []aiops.TransitionKind {
	f.mu.Lock()
	defer f.mu.Unlock()
	kinds := make([]aiops.TransitionKind, len(f.published))
	for i, tr := range f.published {
		kinds[i] = tr.Kind
	}
	return kinds
}

// recur 恢复观察中又出问题：复发一次（经引擎，与状态机发出的同一条路）
func (f *recurRestartFixture) recur(e *engine) {
	high := apiRisk(podRisk(podA, 0.7))
	tr := apiChange(aiops.TransitionRecurred, f.clock, high)
	tr.FromState, tr.ToState, tr.Recurrence = aiops.StateRecovery, aiops.StateWarning, 1
	tr.EpisodeStartedAt = f.clock.Add(-time.Minute)
	e.OnTransition(context.Background(), tr, high)
}

// recurState 库里这起事件的复发次数、状态与复发时间线条数
func (f *recurRestartFixture) recurState(t *testing.T) (recurrence int, state string, recurLines int) {
	t.Helper()
	ctx := context.Background()
	inc, err := f.db.AIOpsIncident.GetByID(ctx, "inc-1")
	if err != nil || inc == nil {
		t.Fatalf("读事件: %v", err)
	}
	timeline, err := f.db.AIOpsIncident.GetTimeline(ctx, "inc-1")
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

// lockRecurrenceWrite 主库里把事件状态改回 warning 的那一句一直报「库被锁」（写锁被别的事务占着）；返回解除的函数
func lockRecurrenceWrite(t *testing.T, conn *sql.DB) (release func()) {
	t.Helper()
	if _, err := conn.Exec(`CREATE TRIGGER hold_recur_lock BEFORE UPDATE OF state ON aiops_incidents
		WHEN NEW.state = 'warning' BEGIN SELECT RAISE(ABORT, 'database is locked'); END`); err != nil {
		t.Fatal(err)
	}
	return func() {
		if _, err := conn.Exec(`DROP TRIGGER hold_recur_lock`); err != nil {
			t.Fatal(err)
		}
	}
}

// blockedRecurrenceAtExit 写锁一直被占到停机：复发留在复发日志里、主库没写成（锁随后放开）
func blockedRecurrenceAtExit(t *testing.T, f *recurRestartFixture) {
	t.Helper()
	before := f.boot(t)
	release := lockRecurrenceWrite(t, f.db.Conn)
	f.recur(before)
	f.stop(t, before)
	release()
	if n := f.journalRows(t); n != 1 {
		t.Fatalf("前提：复发留在复发日志里，实际 %d 行", n)
	}
}

// failingJournal 复发日志：读剩下的行按设定先失败几次（-1 = 一直失败）
type failingJournal struct {
	database.RecurrenceJournal
	listFails int
}

var errJournalUnreadable = errors.New("复发日志读不出")

func (j *failingJournal) ListPending(ctx context.Context) ([]database.PendingRecurrence, error) {
	switch {
	case j.listFails < 0:
		return nil, errJournalUnreadable
	case j.listFails > 0:
		j.listFails--
		return nil, errJournalUnreadable
	}
	return j.RecurrenceJournal.ListPending(ctx)
}
