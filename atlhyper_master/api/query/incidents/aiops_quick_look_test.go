package incidents

import (
	"context"
	"reflect"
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

// oldProse 有结构之前真的模型写的样子：编号小节、条目，每行一个换行
const oldProse = "1. 已确认的现象：\n   - 指标层面：P95 从 45 升到 410 毫秒\n2. 根因判断：原因未知（证据不足）。"

// 只做过自动摘要、没有深入查过的：按结构交的，调查结果里给那几样，列表写最可能的那一句（看不出的写明看不出）；
// 以前存的没有结构，列表不从原文里切一句，事件页给原文、每行各成一段。
// 有了深入查的结论就只看结论；上一轮的摘要不拿来说这一轮
func TestQuickLook_ShownUntilInvestigated(t *testing.T) {
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	engine := core.NewEngine(core.EngineConfig{IncidentRepo: db.AIOpsIncident, GraphRepo: db.AIOpsGraph, BaselineRepo: db.AIOpsBaseline})
	q := &AIOpsQuery{aiopsEngine: engine, aiReportRepo: db.AIReport}
	ctx, now := context.Background(), time.Now().UTC().Truncate(time.Second)
	report := func(id, role, cause, findings string, at time.Time) {
		t.Helper()
		if err := db.AIReport.Create(ctx, &database.AIReport{IncidentID: id, ClusterID: "c1", Role: role, RootCauseAnalysis: cause, Findings: findings, EvidenceAt: at, CreatedAt: at.Add(11 * time.Second)}); err != nil {
			t.Fatal(err)
		}
	}
	ids := []string{"looked", "unclear", "prose", "investigated", "untouched", "again"}
	for _, id := range ids {
		if err := db.AIOpsIncident.CreateIncident(ctx, &database.AIOpsIncident{ID: id, ClusterID: "c1", Subject: "shop/deployment/checkout", RootCause: "shop/deployment/checkout", State: "incident", Severity: "high", StartedAt: now.Add(-time.Hour), CreatedAt: now.Add(-time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	const (
		likely  = `{"verdict":"likely","likely":"内存上限不够用","basis":["上次退出是内存超限"],"missing":"没看堆"}`
		unclear = `{"verdict":"unclear","likely":"","basis":null,"missing":"数据库那边的慢查询"}`
	)
	report("looked", "background", "", `{"verdict":"unclear","likely":"","basis":[],"missing":""}`, now.Add(-50*time.Minute))
	report("looked", "background", "内存上限不够用", likely, now.Add(-40*time.Minute))
	report("unclear", "background", "", unclear, now.Add(-40*time.Minute))
	report("prose", "background", oldProse, "", now.Add(-40*time.Minute))
	report("investigated", "background", "内存上限不够用", likely, now.Add(-50*time.Minute))
	report("investigated", "analysis", "缓存没有上限。", "", now.Add(-40*time.Minute))
	report("again", "background", "内存上限不够用", likely, now.Add(-2*time.Hour)) // 这一轮开始之前写的

	at := now.Add(-40 * time.Minute).Format(time.RFC3339)
	for id, want := range map[string]*model.InvestigationQuickLook{
		"looked":       {At: at, Verdict: "likely", Likely: "内存上限不够用", Basis: []string{"上次退出是内存超限"}, Missing: "没看堆"},
		"unclear":      {At: at, Verdict: "unclear", Basis: []string{}, Missing: "数据库那边的慢查询"},
		"prose":        {At: at, Basis: []string{}, Text: "1. 已确认的现象：\n\n   - 指标层面：P95 从 45 升到 410 毫秒\n\n2. 根因判断：原因未知（证据不足）。"},
		"investigated": nil, "untouched": nil, "again": nil,
	} {
		inv, err := q.GetIncidentInvestigation(ctx, id, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(inv.QuickLook, want) {
			t.Errorf("%s：%+v，要 %+v", id, inv.QuickLook, want)
		}
	}
	causes, err := q.GetIncidentCauses(ctx, "c1", ids[:5])
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]model.IncidentCause{
		"looked": {State: model.InvestigationStateQuick, Statement: "内存上限不够用"}, "unclear": {State: model.InvestigationStateQuickUnclear}, "prose": {State: model.InvestigationStateQuick},
		"investigated": {State: model.InvestigationStateFound, Statement: "缓存没有上限"}, "untouched": {State: model.InvestigationStateNone},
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
