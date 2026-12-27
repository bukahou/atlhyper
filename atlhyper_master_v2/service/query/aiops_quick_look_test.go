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

// 只做过自动摘要、没有深入查过的：调查结果里带着这份初步看法，列表的「为什么」写它的第一句；
// 有了深入查的结论就只看结论；上一轮的摘要不拿来说这一轮
func TestQuickLook_ShownUntilInvestigated(t *testing.T) {
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	engine := core.NewEngine(core.EngineConfig{IncidentRepo: db.AIOpsIncident, GraphRepo: db.AIOpsGraph, BaselineRepo: db.AIOpsBaseline})
	q := &AIOpsQuery{aiopsEngine: engine, aiReportRepo: db.AIReport}
	ctx, now := context.Background(), time.Now().UTC().Truncate(time.Second)
	report := func(id, role, cause string, at time.Time) {
		t.Helper()
		if err := db.AIReport.Create(ctx, &database.AIReport{IncidentID: id, ClusterID: "c1", Role: role, Summary: "checkout 的内存到了上限。已经重启两次。", RootCauseAnalysis: cause, EvidenceAt: at, CreatedAt: at.Add(11 * time.Second)}); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"looked", "investigated", "untouched", "again"} {
		if err := db.AIOpsIncident.CreateIncident(ctx, &database.AIOpsIncident{ID: id, ClusterID: "c1", Subject: "shop/deployment/checkout", RootCause: "shop/deployment/checkout", State: "incident", Severity: "high", StartedAt: now.Add(-time.Hour), CreatedAt: now.Add(-time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	report("looked", "background", "", now.Add(-50*time.Minute))
	report("looked", "background", "多半是内存漏了。要看堆才能确定。", now.Add(-40*time.Minute))
	report("investigated", "background", "多半是内存漏了。", now.Add(-50*time.Minute))
	report("investigated", "analysis", "缓存没有上限。", now.Add(-40*time.Minute))
	report("again", "background", "多半是内存漏了。", now.Add(-2*time.Hour)) // 这一轮开始之前写的

	for id, want := range map[string]*model.InvestigationQuickLook{
		"looked":       {At: now.Add(-40 * time.Minute).Format(time.RFC3339), Cause: "多半是内存漏了。要看堆才能确定。", Summary: "checkout 的内存到了上限。已经重启两次。"},
		"investigated": nil, "untouched": nil, "again": nil,
	} {
		inv, err := q.GetIncidentInvestigation(ctx, id, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := inv.QuickLook; (got == nil) != (want == nil) || got != nil && *got != *want {
			t.Errorf("%s：%+v，要 %+v", id, got, want)
		}
	}
	causes, err := q.GetIncidentCauses(ctx, "c1", []string{"looked", "investigated", "untouched"})
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]model.IncidentCause{
		"looked": {State: model.InvestigationStateQuick, Statement: "多半是内存漏了"}, "investigated": {State: model.InvestigationStateFound, Statement: "缓存没有上限"}, "untouched": {State: model.InvestigationStateNone},
	} {
		if *causes[id] != want {
			t.Errorf("%s 的为什么：%+v，要 %+v", id, *causes[id], want)
		}
	}
	// 没查清的筛选只认深入查过的
	if rows, _, err := q.GetAIOpsIncidents(ctx, aiops.IncidentQueryOpts{ClusterID: "c1", Unclear: true, Limit: 10}); err != nil || len(rows) != 0 {
		t.Errorf("没查清的：%d %v", len(rows), err)
	}
}
