package core

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/database/repo"
	"AtlHyper/atlhyper_master_v2/database/sqlite"
)

var errReadFailed = errors.New("读库失败")

// flakyIncidentRepo 事件库：列表与计数按设定先失败几次（-1 = 一直失败），其余照常
type flakyIncidentRepo struct {
	database.AIOpsIncidentRepository
	mu                    sync.Mutex
	listFails, countFails int
}

func (r *flakyIncidentRepo) fail(n *int) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case *n < 0:
		return true
	case *n > 0:
		*n--
		return true
	}
	return false
}

func (r *flakyIncidentRepo) List(ctx context.Context, opts database.AIOpsIncidentQueryOpts) ([]*database.AIOpsIncident, error) {
	if r.fail(&r.listFails) {
		return nil, errReadFailed
	}
	return r.AIOpsIncidentRepository.List(ctx, opts)
}

func (r *flakyIncidentRepo) Count(ctx context.Context, opts database.AIOpsIncidentQueryOpts) (int, error) {
	if r.fail(&r.countFails) {
		return 0, errReadFailed
	}
	return r.AIOpsIncidentRepository.Count(ctx, opts)
}

// restoreFixture 库里已有一起没关闭的警告（主体 api），之后换一个完整的新引擎从这个库启动
type restoreFixture struct {
	db      *database.DB
	clock   time.Time
	created []aiops.IncidentTransition
}

func newRestoreFixture(t *testing.T) *restoreFixture {
	t.Helper()
	db, err := database.NewDatabase(database.Config{Type: "sqlite", Path: filepath.Join(t.TempDir(), "t.db")}, sqlite.NewDialect())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Conn.Close() })
	repo.Init(db, sqlite.NewDialect())
	f := &restoreFixture{db: db, clock: time.Date(2026, 12, 1, 6, 0, 0, 0, time.UTC)}

	before := newIncidentEngine(db.AIOpsIncident)
	high := apiRisk(podRisk(podA, 0.3))
	created := apiChange(aiops.TransitionCreated, f.clock.Add(-5*time.Minute), high)
	created.FromState, created.ToState = aiops.StateHealthy, aiops.StateWarning
	before.OnTransition(context.Background(), created, high)
	return f
}

// start 用 incidentRepo（可能读失败）装一个完整的引擎并启动；返回引擎与 Start 的结果
func (f *restoreFixture) start(t *testing.T, incidentRepo database.AIOpsIncidentRepository) (*engine, error) {
	t.Helper()
	e := NewEngine(EngineConfig{GraphRepo: f.db.AIOpsGraph, BaselineRepo: f.db.AIOpsBaseline, IncidentRepo: incidentRepo}).(*engine)
	e.sm.SetClock(func() time.Time { return f.clock })
	e.retrySleep = func(context.Context, time.Duration) error { return nil }
	e.SubscribeTransitions(func(tr aiops.IncidentTransition) {
		if tr.Kind == aiops.TransitionCreated {
			f.created = append(f.created, tr)
		}
	})
	err := e.Start(context.Background())
	t.Cleanup(func() { _ = e.Stop() })
	return e, err
}

// keepFailing 同一个故障接着在：每 10 秒评估一次，持续 3 分钟（超过建事件要的 2 分钟）
func (f *restoreFixture) keepFailing(e *engine) {
	high := apiRisk(podRisk(podA, 0.3))
	for i := 0; i < 18; i++ {
		f.clock = f.clock.Add(10 * time.Second)
		e.sm.Evaluate(context.Background(), "c1", map[string]*aiops.SubjectRisk{apiSubject: high})
	}
}

// openFor 库里这个主体没关闭的事件有几起
func (f *restoreFixture) openFor(t *testing.T, subject string) int {
	t.Helper()
	rows, err := f.db.AIOpsIncident.List(context.Background(), database.AIOpsIncidentQueryOpts{})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, r := range rows {
		if r.Subject == subject && r.ResolvedAt == nil {
			n++
		}
	}
	return n
}

// 启动时从库里恢复进行中的事件：列表或计数读失败一次，之后读得到——同一个持续的故障不另开一起、不多发开立；
// 对照：一次都没失败时同样只有原来那一起
func TestStart_RestoreReadFailsOnceThenSucceeds(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		listFails, countFails int
	}{
		{"对照：读成功", 0, 0},
		{"列表失败一次", 1, 0},
		{"计数失败一次", 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRestoreFixture(t)
			e, err := f.start(t, &flakyIncidentRepo{AIOpsIncidentRepository: f.db.AIOpsIncident, listFails: tc.listFails, countFails: tc.countFails})
			if err != nil {
				t.Fatalf("重试后读到了，启动应成功: %v", err)
			}
			if entry := e.sm.GetEntry("c1", apiSubject); entry == nil || entry.IncidentID != "inc-1" {
				t.Fatalf("原来那一起应恢复到状态机: %+v", entry)
			}
			f.keepFailing(e)
			if len(f.created) != 0 || f.openFor(t, apiSubject) != 1 {
				t.Fatalf("不另开、不多发开立: 开立 %d 次，没关闭的 %d 起", len(f.created), f.openFor(t, apiSubject))
			}
		})
	}
}

// 一直读不到：启动失败，不带着空的状态往下评估（不会因此另开一起）
func TestStart_RestoreKeepsFailingFailsStart(t *testing.T) {
	f := newRestoreFixture(t)
	e, err := f.start(t, &flakyIncidentRepo{AIOpsIncidentRepository: f.db.AIOpsIncident, listFails: -1})
	if err == nil {
		f.keepFailing(e)
		t.Fatalf("一直读不到进行中的事件时启动应失败；实际启动成功，之后开立 %d 次、没关闭的 %d 起", len(f.created), f.openFor(t, apiSubject))
	}
	if !errors.Is(err, errReadFailed) {
		t.Errorf("启动失败的原因应带上读库的错误: %v", err)
	}
}
