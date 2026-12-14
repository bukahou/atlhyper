package enricher

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/ai"
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/cogroup"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/database/repo"
	"AtlHyper/atlhyper_master_v2/database/sqlite"
	"AtlHyper/atlhyper_master_v2/model"
)

func openResumeDB(t *testing.T) *database.DB {
	t.Helper()
	db, err := database.NewDatabase(database.Config{Type: "sqlite", Path: filepath.Join(t.TempDir(), "t.db")}, sqlite.NewDialect())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Conn.Close() })
	repo.Init(db, sqlite.NewDialect())
	return db
}

// trackerHolds 归组规则（重启后从库里放回的 Tracker）给自动调查的结果
type trackerHolds struct{ t *cogroup.Tracker }

func (h trackerHolds) CoGroupHold(id string) aiops.CoGroupHold {
	x := h.t.Hold(id)
	return aiops.CoGroupHold{Until: x.Until, GroupID: x.GroupID, Representative: x.Representative}
}

// restartWith 模拟主控重启：从库里放回归组（与引擎启动时同一个读法），新的触发器（去重表是空的），接着定重启前没定下来的
func restartWith(t *testing.T, db *database.DB, svc ai.AIService) *backgroundTrigger {
	t.Helper()
	ctx := context.Background()
	rows, err := db.AIOpsIncident.ListForCoGroups(ctx, time.Now().Add(-2*time.Duration(model.CoGroupWindowSeconds)*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	tracker := cogroup.NewTracker()
	var opened []cogroup.Opened
	for _, row := range rows {
		opened = append(opened, cogroup.Opened{IncidentID: row.ID, ClusterID: row.ClusterID, Rule: cogroup.RuleOf(row.Source, row.ConditionID, row.DetectorKey),
			Subject: row.Subject, OpenedAt: row.CreatedAt, GroupID: row.CoGroupID})
	}
	tracker.Restore(opened)
	e := NewEnricher(db.AIOpsIncident, db.AIReport, svc)
	e.SetCoGroups(trackerHolds{tracker})
	bt := &backgroundTrigger{enricher: e, seen: map[autoDedupKey]time.Time{}, queue: make(chan triggerEvent, 16), done: make(chan struct{})}
	e.bgTrigger = bt
	e.ResumeAutoInvestigations(ctx)
	for len(bt.queue) > 0 {
		bt.processSync(<-bt.queue)
	}
	return bt
}

func skipsOf(t *testing.T, db *database.DB, id string) int {
	t.Helper()
	rows, err := db.AIOpsIncident.GetTimeline(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, row := range rows {
		if row.EventType == aiops.TimelineInvestigationSkipped {
			n++
		}
	}
	return n
}

func autoReportsOf(t *testing.T, db *database.DB, id string) int {
	t.Helper()
	reports, err := db.AIReport.ListByIncident(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return len(autoRunsOf(reports))
}

// 代表在等窗口结束时主控重启：重启后（窗口已过）马上只查代表一次，组员各记一条 grouped；
// 只有它自己的（等 5 秒的那种）照样查。再重启一次：已查过的不再查，组员不重复记。
// 很久以前开立的、系统自己发现的不在接着定的范围里
func TestResumeAutoInvestigations_WaitingGroupSurvivesRestart(t *testing.T) {
	db := openResumeDB(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	at := now.Add(-130 * time.Second)
	create := func(inc *database.AIOpsIncident) {
		if err := db.AIOpsIncident.CreateIncident(ctx, inc); err != nil {
			t.Fatal(err)
		}
	}
	for _, x := range []struct{ id, host string }{{"inc-a", "a.example.com"}, {"inc-b", "b.example.com"}, {"inc-c", "c.example.com"}} {
		inc := probeIncident(x.id, x.host, at)
		inc.CoGroupID = ""
		create(inc)
	}
	if err := db.AIOpsIncident.SetCoGroup(ctx, "inc-a", []string{"inc-a", "inc-b", "inc-c"}); err != nil {
		t.Fatal(err)
	}
	alone := &database.AIOpsIncident{ID: "inc-x", ClusterID: "cluster-1", State: "warning", Severity: "high", Subject: "shop/deployment/web",
		Source: database.IncidentSourceCondition, ConditionID: "cond-1", StartedAt: now.Add(-60 * time.Second), CreatedAt: now.Add(-60 * time.Second)}
	create(alone)
	old := probeIncident("inc-old", "old.example.com", now.Add(-3*time.Hour))
	old.CoGroupID = ""
	create(old)
	create(&database.AIOpsIncident{ID: "inc-risk", ClusterID: "cluster-1", State: "incident", Severity: "high", Subject: "shop/deployment/api",
		Source: database.IncidentSourceDetected, StartedAt: now.Add(-30 * time.Second), CreatedAt: now.Add(-30 * time.Second)})

	svc := newMockAIService(`{"summary":"s","rootCauseAnalysis":"r","recommendations":[]}`)
	restartWith(t, db, svc)
	if svc.callCount.Load() != 2 {
		t.Fatalf("重启后只查代表与只有它自己的那一起（调了 %d 次）", svc.callCount.Load())
	}
	if autoReportsOf(t, db, "inc-a") != 1 || autoReportsOf(t, db, "inc-x") != 1 {
		t.Errorf("代表与单独的一起各一份自动调查")
	}
	for _, id := range []string{"inc-b", "inc-c"} {
		if autoReportsOf(t, db, id) != 0 || skipsOf(t, db, id) != 1 {
			t.Errorf("%s：组员不查、记一条 grouped（%d 条）", id, skipsOf(t, db, id))
		}
	}
	if skipsOf(t, db, "inc-a") != 0 || autoReportsOf(t, db, "inc-old") != 0 || autoReportsOf(t, db, "inc-risk") != 0 {
		t.Errorf("代表不记跳过；很久以前的、系统自己发现的不接着定")
	}

	again := newMockAIService(`{"summary":"s","rootCauseAnalysis":"r","recommendations":[]}`)
	restartWith(t, db, again)
	if again.callCount.Load() != 0 {
		t.Errorf("已查过的重启后不再查（调了 %d 次）", again.callCount.Load())
	}
	for _, id := range []string{"inc-b", "inc-c"} {
		if skipsOf(t, db, id) != 1 {
			t.Errorf("%s：组员不重复记 grouped（%d 条）", id, skipsOf(t, db, id))
		}
	}
}

// 代表的窗口还没结束就重启：重启后先不查（到窗口结束再交回队列），也不算已触发
func TestResumeAutoInvestigations_RepresentativeStillWaits(t *testing.T) {
	db := openResumeDB(t)
	ctx := context.Background()
	at := time.Now().UTC().Truncate(time.Second).Add(-20 * time.Second)
	for _, x := range []struct{ id, host string }{{"inc-a", "a.example.com"}, {"inc-b", "b.example.com"}, {"inc-c", "c.example.com"}} {
		inc := probeIncident(x.id, x.host, at)
		inc.CoGroupID = ""
		if err := db.AIOpsIncident.CreateIncident(ctx, inc); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.AIOpsIncident.SetCoGroup(ctx, "inc-a", []string{"inc-a", "inc-b", "inc-c"}); err != nil {
		t.Fatal(err)
	}
	svc := newMockAIService(`{"summary":"s","rootCauseAnalysis":"r","recommendations":[]}`)
	bt := restartWith(t, db, svc)
	if svc.callCount.Load() != 0 || len(bt.seen) != 0 {
		t.Errorf("窗口没结束：先不查、不算已触发（调了 %d 次）", svc.callCount.Load())
	}
	if skipsOf(t, db, "inc-b") != 1 {
		t.Errorf("组员照样记一条 grouped")
	}
}
