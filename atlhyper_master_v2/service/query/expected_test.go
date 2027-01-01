package query

import (
	"context"
	"fmt"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/core"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
)

// 首页与侧栏的数、近 7 天的起数、反复出问题的对象、服务页与依赖图的源头：计划内的中断都不算，另给一个数；转成正常故障后全都算
func TestExpected_NotCounted(t *testing.T) {
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	engine := core.NewEngine(core.EngineConfig{IncidentRepo: db.AIOpsIncident, GraphRepo: db.AIOpsGraph, BaselineRepo: db.AIOpsBaseline})
	q := &AIOpsQuery{aiopsEngine: engine}
	ctx := context.Background()
	started := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	until := started.Add(10 * time.Minute)
	for _, inc := range []*database.AIOpsIncident{
		{ID: "normal", Subject: "shop/deployment/api", RootCause: "shop/deployment/api", State: "incident"},
		{ID: "planned", Subject: "shop/deployment/web", RootCause: "shop/deployment/web", State: "incident", ExpectedKind: "rollout", ExpectedLabel: "web", ExpectedUntil: &until},
	} {
		inc.ClusterID, inc.Severity, inc.Source, inc.StartedAt, inc.CreatedAt = "c1", "critical", "detected", started, started
		if err := db.AIOpsIncident.CreateIncident(ctx, inc); err != nil {
			t.Fatal(err)
		}
	}
	check := func(step string, normal, planned int) {
		t.Helper()
		o, err := q.GetIncidentsOverview(ctx, "c1", time.UTC, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if o.Active != normal || len(o.ActiveList) != normal || o.Last7d != normal || o.Last7dSevere != normal || o.ExpectedLast7d != planned {
			t.Errorf("%s 首页：进行中 %d、近 7 天 %d（严重 %d）、计划内 %d，要 %d / %d", step, o.Active, o.Last7d, o.Last7dSevere, o.ExpectedLast7d, normal, planned)
		}
		c, err := q.GetAIOpsIncidentCounts(ctx, "c1", true)
		if err != nil {
			t.Fatal(err)
		}
		if c.All != normal || c.Active != normal || c.Unowned != normal || c.Expected != planned {
			t.Errorf("%s 筛选的个数：%+v", step, c)
		}
		if roots := activeIncidentRoots(ctx, engine, "c1"); len(roots) != normal {
			t.Errorf("%s 标源头的：%d 起，要 %d", step, len(roots), normal)
		}
	}
	check("计划内", 1, 1)
	if err := db.AIOpsIncident.MarkExpectedOverdue(ctx, "planned", started.Add(12*time.Minute)); err != nil {
		t.Fatal(err)
	}
	check("转成正常故障后", 2, 0)
}

// 以前出过几起：计划内的中断不算
func TestExpected_NotInSimilar(t *testing.T) {
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	engine := core.NewEngine(core.EngineConfig{IncidentRepo: db.AIOpsIncident, GraphRepo: db.AIOpsGraph, BaselineRepo: db.AIOpsBaseline})
	ctx := context.Background()
	at := time.Now().UTC().Add(-time.Hour)
	for id, kind := range map[string]string{"normal": "", "planned": "rollout"} {
		if err := db.AIOpsIncident.CreateIncident(ctx, &database.AIOpsIncident{ID: id, ClusterID: "c1", State: "stable", Severity: "high", Subject: "shop/deployment/web",
			RootCause: "shop/deployment/web", StartedAt: at, CreatedAt: at, ExpectedKind: kind}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := engine.GetIncidentPatterns(ctx, "c1", "shop/deployment/web", at.Add(-time.Hour))
	if err != nil || len(got) != 1 || got[0].PatternCount != 1 || got[0].Incidents[0].ID != "normal" {
		t.Errorf("只算正常故障：%+v %v", got, err)
	}
}

// 复盘状态还没记下来的计划内事件写「不需要」；同样严重的正常故障写「还没有稿」
func TestExpected_PostmortemDefault(t *testing.T) {
	list := []*aiops.Incident{
		{ID: "planned", Severity: "critical", State: aiops.StateStable, Expected: &aiops.IncidentExpected{Kind: aiops.ExpectedKindRollout}},
		{ID: "normal", Severity: "critical", State: aiops.StateStable},
	}
	q := &AIOpsQuery{postmortems: &fakePostmortemRepo{}}
	if err := q.withPostmortems(context.Background(), list); err != nil {
		t.Fatal(err)
	}
	if list[0].PostmortemStatus != model.PostmortemSkipped || list[1].PostmortemStatus != model.PostmortemNone {
		t.Errorf("复盘状态：%s %s", list[0].PostmortemStatus, list[1].PostmortemStatus)
	}
}

// 处理人一栏：计划内的中断没人认领时写「不需要认领」，进行中、恢复了都一样；有人认领、因失联关闭、转成正常故障的照平时的规则
func TestExpected_OwnerStatus(t *testing.T) {
	overdue := time.Date(2026, 1, 5, 3, 12, 0, 0, time.UTC)
	planned := &aiops.IncidentExpected{Kind: aiops.ExpectedKindRollout, Label: "web"}
	turned := &aiops.IncidentExpected{Kind: aiops.ExpectedKindRollout, Label: "web", OverdueAt: &overdue}
	list := []*aiops.Incident{
		{ID: "planned-active", State: aiops.StateIncident, Expected: planned},
		{ID: "planned-recovered", State: aiops.StateStable, Expected: planned},
		{ID: "planned-claimed", State: aiops.StateIncident, Expected: planned},
		{ID: "planned-lost", State: aiops.StateStable, CloseReason: aiops.CloseReasonStale, Expected: planned},
		{ID: "turned-active", State: aiops.StateIncident, Expected: turned},
		{ID: "turned-recovered", State: aiops.StateStable, Expected: turned},
		{ID: "normal", State: aiops.StateIncident},
	}
	q := &AIOpsQuery{owners: &fakeOwners{m: map[string]*database.IncidentOwner{"planned-claimed": {IncidentID: "planned-claimed", UserID: 1, Name: "alice"}}}}
	if err := q.withOwners(context.Background(), list); err != nil {
		t.Fatal(err)
	}
	want := []string{aiops.OwnerNotNeeded, aiops.OwnerNotNeeded, aiops.OwnerClaimed, aiops.OwnerLostClosed, aiops.OwnerUnclaimed, aiops.OwnerSelfRecovered, aiops.OwnerUnclaimed}
	for i, inc := range list {
		if inc.OwnerStatus != want[i] {
			t.Errorf("%s：%q，要 %q", inc.ID, inc.OwnerStatus, want[i])
		}
	}
}

// 搜索结果：进行中的计划内中断不标红、副标题里带「计划内」；转成正常故障后与别的事件一样
func TestExpected_SearchTone(t *testing.T) {
	overdue := time.Date(2026, 1, 5, 3, 12, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		expected *aiops.IncidentExpected
		tone     string
		planned  string
	}{
		"正常故障":   {nil, "crit", "false"},
		"计划内":    {&aiops.IncidentExpected{Kind: aiops.ExpectedKindRollout}, "", "true"},
		"转成正常故障": {&aiops.IncidentExpected{Kind: aiops.ExpectedKindRollout, OverdueAt: &overdue}, "crit", "false"},
	} {
		h := incidentHit(&aiops.Incident{ID: "inc-1", State: aiops.StateIncident, Severity: "critical", SubjectName: "web", Expected: c.expected})
		if h.Tone != c.tone || h.Subtitle.Params["expected"] != c.planned {
			t.Errorf("%s：颜色 %q、计划内 %q，要 %q、%q", name, h.Tone, h.Subtitle.Params["expected"], c.tone, c.planned)
		}
	}
}

// 计划内的中断从库里读、收成几行：同一条时段隔周那次算第二次；转成正常故障的不算；断得最近的在前
func TestPlannedRepeats_FromStore(t *testing.T) {
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	engine := core.NewEngine(core.EngineConfig{IncidentRepo: db.AIOpsIncident, GraphRepo: db.AIOpsGraph, BaselineRepo: db.AIOpsBaseline})
	q := &AIOpsQuery{aiopsEngine: engine}
	ctx := context.Background()
	if rows, err := q.GetAIOpsPlannedRepeats(ctx, "c1"); len(rows) != 0 || err != nil {
		t.Fatalf("没有计划内的中断：%+v %v", rows, err)
	}
	start := time.Now().UTC().Add(-2 * time.Hour).Truncate(time.Second)
	add := func(n int, prefix, ref, label string, startedAt time.Time) {
		t.Helper()
		until := startedAt.Add(19 * time.Minute)
		for i := range n {
			id, startedAt := fmt.Sprintf("%s-%d", prefix, i), startedAt.Add(time.Duration(i)*time.Second) // 一起一起地断开
			if err := db.AIOpsIncident.CreateIncident(ctx, &database.AIOpsIncident{ID: id, ClusterID: "c1", Subject: "shop/ingress/" + id, RootCause: "shop/ingress/" + id,
				State: "recovery", Severity: "critical", Source: "detector", StartedAt: startedAt, CreatedAt: startedAt,
				ExpectedKind: aiops.ExpectedKindWindow, ExpectedRef: ref, ExpectedLabel: label, ExpectedUntil: &until}); err != nil {
				t.Fatal(err)
			}
			if err := db.AIOpsIncident.SetAnomalyDuration(ctx, id, startedAt.Add(2*time.Minute)); err != nil {
				t.Fatal(err)
			}
			if err := db.AIOpsIncident.Resolve(ctx, id, startedAt.Add(10*time.Minute), aiops.CloseReasonRecovered); err != nil {
				t.Fatal(err)
			}
		}
	}
	add(3, "last-week", "7", "每周重启", start.Add(-7*24*time.Hour))
	add(2, "other", "9", "换交换机", start.Add(-time.Hour))
	add(22, "now", "7", "每周重启", start)
	if err := db.AIOpsIncident.MarkExpectedOverdue(ctx, "now-3", start.Add(19*time.Minute)); err != nil {
		t.Fatal(err)
	}
	rows, err := q.GetAIOpsPlannedRepeats(ctx, "c1")
	if err != nil || len(rows) != 2 {
		t.Fatalf("%+v %v", rows, err)
	}
	weekly := rows[0]
	if weekly.Expected.Label != "每周重启" || weekly.Times != 2 || weekly.Objects != 21 || weekly.Ongoing != 0 || weekly.TypicalSeconds == nil || *weekly.TypicalSeconds != 120 {
		t.Errorf("两次、最近一次 21 个（1 个转成了正常故障）、每次两分钟：%+v", weekly)
	}
	if rows[1].Expected.Label != "换交换机" || rows[1].Times != 1 {
		t.Errorf("%+v", rows[1])
	}
}
