package services

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/core"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
)

// 服务页与依赖图的源头：计划内的中断不算；转成正常故障后也算
func TestActiveIncidentRoots_Expected(t *testing.T) {
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	engine := core.NewEngine(core.EngineConfig{IncidentRepo: db.AIOpsIncident, GraphRepo: db.AIOpsGraph, BaselineRepo: db.AIOpsBaseline})
	started := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	until := started.Add(10 * time.Minute)
	for _, inc := range []*database.AIOpsIncident{
		{ID: "normal", Subject: "shop/deployment/api", RootCause: "shop/deployment/api", State: "incident"},
		{ID: "planned", Subject: "shop/deployment/web", RootCause: "shop/deployment/web", State: "incident", ExpectedKind: "rollout", ExpectedLabel: "web", ExpectedUntil: &until},
	} {
		inc.ClusterID, inc.Severity, inc.Source, inc.StartedAt, inc.CreatedAt = "c1", "critical", "detected", started, started
		if err := db.AIOpsIncident.CreateIncident(t.Context(), inc); err != nil {
			t.Fatal(err)
		}
	}
	if roots := activeIncidentRoots(t.Context(), engine, "c1"); len(roots) != 1 || roots[0].id != "normal" {
		t.Errorf("计划内：%+v", roots)
	}
	if err := db.AIOpsIncident.MarkExpectedOverdue(t.Context(), "planned", started.Add(12*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if roots := activeIncidentRoots(t.Context(), engine, "c1"); len(roots) != 2 {
		t.Errorf("转成正常故障后：%+v", roots)
	}
}
