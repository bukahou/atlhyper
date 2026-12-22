package query

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/core"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/database/repo"
	"AtlHyper/atlhyper_master_v2/database/sqlite"
	"AtlHyper/atlhyper_master_v2/database/sqlite/sqlitetest"
	"AtlHyper/atlhyper_master_v2/model"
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
