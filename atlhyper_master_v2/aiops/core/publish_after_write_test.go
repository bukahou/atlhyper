package core

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/database/repo"
	"AtlHyper/atlhyper_master_v2/database/sqlite"
)

func openIncidentDB(t *testing.T) *database.DB {
	t.Helper()
	db, err := database.NewDatabase(database.Config{Type: "sqlite", Path: filepath.Join(t.TempDir(), "t.db")}, sqlite.NewDialect())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Conn.Close() })
	repo.Init(db, sqlite.NewDialect())
	return db
}

// readBackOnReceive 订阅：收到变化时回读这起事件，记下「种类:读没读到」
func readBackOnReceive(e *engine, db *database.DB) *[]string {
	var seen []string
	e.SubscribeTransitions(func(tr aiops.IncidentTransition) {
		inc, err := db.AIOpsIncident.GetByID(context.Background(), tr.IncidentID)
		seen = append(seen, fmt.Sprintf("%s:%v", tr.Kind, err == nil && inc != nil))
	})
	return &seen
}

func createdAndEscalated(at time.Time) (aiops.IncidentTransition, aiops.IncidentTransition, *aiops.SubjectRisk) {
	high := apiRisk(podRisk(podA, 0.6))
	created := apiChange(aiops.TransitionCreated, at, high)
	created.FromState, created.ToState = aiops.StateHealthy, aiops.StateWarning
	escalated := apiChange(aiops.TransitionEscalated, at.Add(5*time.Minute), high)
	escalated.FromState, escalated.ToState, escalated.ReachedIncident = aiops.StateWarning, aiops.StateIncident, true
	return created, escalated, high
}

// 建事件那一行写库时存储卡住（进了重试队列）：订阅方（自动调查、复盘、通知）在写成之前收不到这次变化；
// 写成之后按原来的先后收到（开立在升级之前），收到时回读得到这起事件
func TestOnTransition_PublishedAfterQueuedWriteLands(t *testing.T) {
	db := openIncidentDB(t)
	e := newIncidentEngine(db.AIOpsIncident)
	clock := time.Date(2026, 12, 1, 6, 0, 0, 0, time.UTC)
	e.incidentStore.SetClock(func() time.Time { return clock })
	seen := readBackOnReceive(e, db)

	if _, err := db.Conn.Exec(`CREATE TRIGGER lock_create BEFORE INSERT ON aiops_incidents
		BEGIN SELECT RAISE(ABORT, 'database is locked'); END`); err != nil {
		t.Fatal(err)
	}
	created, escalated, high := createdAndEscalated(clock)
	e.OnTransition(context.Background(), created, high)
	e.OnTransition(context.Background(), escalated, high)
	if len(*seen) != 0 {
		t.Fatalf("写库还没成，订阅方不应收到：%v", *seen)
	}

	if _, err := db.Conn.Exec(`DROP TRIGGER lock_create`); err != nil {
		t.Fatal(err)
	}
	clock = clock.Add(5 * time.Second)
	e.incidentStore.FlushPending(context.Background())
	if len(*seen) != 0 {
		t.Fatalf("还在退避期内（没去写），订阅方仍不应收到：%v", *seen)
	}
	clock = clock.Add(10 * time.Second)
	e.incidentStore.FlushPending(context.Background())
	if want := []string{"created:true", "escalated:true"}; fmt.Sprint(*seen) != fmt.Sprint(want) {
		t.Fatalf("写成之后按先后收到、回读得到：%v, want %v", *seen, want)
	}
}

// 对照：写库立即成功时与原来一样，变化在 OnTransition 返回之前就发出，回读得到
func TestOnTransition_PublishedImmediatelyWhenWritten(t *testing.T) {
	db := openIncidentDB(t)
	e := newIncidentEngine(db.AIOpsIncident)
	seen := readBackOnReceive(e, db)
	created, escalated, high := createdAndEscalated(time.Date(2026, 12, 1, 6, 0, 0, 0, time.UTC))
	e.OnTransition(context.Background(), created, high)
	if want := []string{"created:true"}; fmt.Sprint(*seen) != fmt.Sprint(want) {
		t.Fatalf("写成即发：%v", *seen)
	}
	e.OnTransition(context.Background(), escalated, high)
	if want := []string{"created:true", "escalated:true"}; fmt.Sprint(*seen) != fmt.Sprint(want) {
		t.Fatalf("写成即发：%v", *seen)
	}
}

// 存储一直卡着、主控停机：积压的写入丢弃（日志里逐步留痕），排着的变化照样发给订阅方——宁可库里没写上，
// 也不让人以为没出事（读回不到这一起）
func TestStop_PublishesQueuedTransitionsWhenWritesNeverLand(t *testing.T) {
	f := newRestoreFixture(t)
	e, err := f.start(t, f.db.AIOpsIncident)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	e.SubscribeTransitions(func(tr aiops.IncidentTransition) { got = append(got, string(tr.Kind)+":"+tr.IncidentID) })
	if _, err := f.db.Conn.Exec(`CREATE TRIGGER lock_create BEFORE INSERT ON aiops_incidents
		BEGIN SELECT RAISE(ABORT, 'database is locked'); END`); err != nil {
		t.Fatal(err)
	}
	risk := &aiops.SubjectRisk{SubjectKey: "shop/deployment/web", RFinal: 0.6, Lead: podRisk("shop/pod/web-1", 0.6)}
	risk.Members = []*aiops.EntityRisk{risk.Lead}
	created := aiops.IncidentTransition{Kind: aiops.TransitionCreated, IncidentID: "inc-2", ClusterID: "c1", SubjectKey: "shop/deployment/web",
		RootCause: "shop/pod/web-1", Severity: "medium", RFinal: 0.6, PeakRisk: 0.6, FromState: aiops.StateHealthy, ToState: aiops.StateWarning, At: f.clock}
	e.OnTransition(context.Background(), created, risk)
	if len(got) != 0 {
		t.Fatalf("写库还没成，不应先发：%v", got)
	}
	if err := e.Stop(); err != nil {
		t.Fatal(err)
	}
	if want := []string{"created:inc-2"}; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("停机时写不进去的变化照样发出：%v", got)
	}
	if inc, _ := f.db.AIOpsIncident.GetByID(context.Background(), "inc-2"); inc != nil {
		t.Errorf("库被锁着，这一起不应写进去：%+v", inc)
	}
}
