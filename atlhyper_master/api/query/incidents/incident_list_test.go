package incidents

import (
	"context"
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

// 列表的两种筛选与「为什么」从库里读：没查清的按最近一次结论，反复出现的按同一个对象的同一种事收成一行、写几次；七天的几个数同一份
func TestIncidentList_UnclearRepeatedAndCauses(t *testing.T) {
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	engine := core.NewEngine(core.EngineConfig{IncidentRepo: db.AIOpsIncident, GraphRepo: db.AIOpsGraph, BaselineRepo: db.AIOpsBaseline})
	q := &AIOpsQuery{aiopsEngine: engine, aiReportRepo: db.AIReport}
	ctx, now := context.Background(), time.Now().UTC().Truncate(time.Second)
	add := func(id, subject string, ago, lasted time.Duration) {
		t.Helper()
		at := now.Add(-ago)
		if err := db.AIOpsIncident.CreateIncident(ctx, &database.AIOpsIncident{ID: id, ClusterID: "c1", Subject: subject, RootCause: subject, State: "incident", Severity: "high", StartedAt: at, CreatedAt: at}); err != nil {
			t.Fatal(err)
		}
		if err := db.AIOpsIncident.SetAnomalyDuration(ctx, id, at.Add(lasted)); err != nil {
			t.Fatal(err)
		}
		if err := db.AIOpsIncident.Resolve(ctx, id, at.Add(lasted), aiops.CloseReasonRecovered); err != nil {
			t.Fatal(err)
		}
		if err := db.AIOpsIncident.UpsertSignal(ctx, &database.AIOpsIncidentSignal{IncidentID: id, EntityKey: subject, Metric: "container_anomaly", LastSeen: at, MaxScore: 0.8, Reason: "CrashLoopBackOff"}); err != nil {
			t.Fatal(err)
		}
	}
	report := func(id, findings string) {
		t.Helper()
		if err := db.AIReport.Create(ctx, &database.AIReport{IncidentID: id, ClusterID: "c1", Role: "analysis", Findings: findings, CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	add("a1", "shop/deployment/checkout", 3*time.Hour, 6*time.Minute)
	add("a2", "shop/deployment/checkout", 30*time.Hour, 10*time.Minute)
	add("a3", "shop/deployment/checkout", 50*time.Hour, 20*time.Minute)
	add("b1", "shop/deployment/cart", 5*time.Hour, 2*time.Minute)
	add("c1", "shop/deployment/web", 7*time.Hour, 3*time.Minute)
	const found = `{"causes":{"direct":{"statement":"内存漏了。","confidence":0.9,"clear":true},"root":{"statement":"缓存没有上限。","confidence":0.9,"clear":true},"gap":""}}`
	const half = `{"causes":{"direct":{"statement":"数据库慢了","confidence":0.9,"clear":true},"root":{"statement":"","confidence":0.1,"clear":false},"gap":"数据库的指标"}}`
	report("a1", half)
	report("a1", found) // 又查了一次：按最近一次
	report("b1", half)
	if err := db.AIOpsIncident.AddTimeline(ctx, &database.AIOpsIncidentTimeline{IncidentID: "c1", Timestamp: now, EventType: aiops.TimelineInvestigationFailed, Detail: "{}"}); err != nil {
		t.Fatal(err)
	}

	list := func(opts aiops.IncidentQueryOpts) (ids []string) {
		opts.ClusterID, opts.Limit, opts.Described = "c1", 50, true
		rows, total, err := q.GetAIOpsIncidents(ctx, opts)
		if err != nil || total != len(rows) {
			t.Fatalf("%d %v", total, err)
		}
		for _, r := range rows {
			if r.What == nil || r.What.Kind != aiops.WhatContainer {
				t.Errorf("%s 没有存下的按证据写：%+v", r.ID, r.What)
			}
			ids = append(ids, r.ID)
		}
		return ids
	}
	if got := list(aiops.IncidentQueryOpts{Unclear: true}); len(got) != 1 || got[0] != "b1" {
		t.Errorf("没查清的：%v", got)
	}
	if got := list(aiops.IncidentQueryOpts{Repeated: true}); len(got) != 1 || got[0] != "a1" {
		t.Errorf("反复出现的一个对象一行，列最近的那一起：%v", got)
	}
	if got := list(aiops.IncidentQueryOpts{Repeated: true, Unclear: true}); len(got) != 0 {
		t.Errorf("反复出现、又没查清的：%v", got)
	}
	repeated, _, err := q.GetAIOpsIncidents(ctx, aiops.IncidentQueryOpts{ClusterID: "c1", Repeated: true, Limit: 50})
	if err != nil || repeated[0].Repeat == nil || repeated[0].Repeat.Times != 3 || !repeated[0].Repeat.PreviousAt.Equal(now.Add(-30*time.Hour)) {
		t.Errorf("写几次、上一次是什么时候：%+v %v", repeated[0].Repeat, err)
	}
	if all, _, err := q.GetAIOpsIncidents(ctx, aiops.IncidentQueryOpts{ClusterID: "c1", Limit: 50}); err != nil || all[0].Repeat != nil {
		t.Errorf("没按它筛时不写：%+v %v", all[0].Repeat, err)
	}
	counts, err := q.GetAIOpsIncidentCounts(ctx, "c1", true)
	if err != nil || counts.All != 5 || counts.Unclear != 1 || counts.Repeated != 1 {
		t.Errorf("%+v %v", counts, err)
	}
	causes, err := q.GetIncidentCauses(ctx, "c1", []string{"a1", "a2", "b1", "c1"})
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]model.IncidentCause{
		"a1": {State: model.InvestigationStateFound, Statement: "缓存没有上限"},
		"a2": {State: model.InvestigationStateNone},
		"b1": {State: model.InvestigationStatePartial, Statement: "数据库慢了", Gap: "数据库的指标"},
		"c1": {State: model.InvestigationStateFailed},
	} {
		if *causes[id] != want {
			t.Errorf("%s：%+v，要 %+v", id, *causes[id], want)
		}
	}
	week, err := q.GetIncidentsOverview(ctx, "c1", time.UTC, now)
	if err != nil {
		t.Fatal(err)
	}
	if week.Known7d != 2 || week.MedianSeconds == nil || *week.MedianSeconds != 360 || week.Common == nil || *week.Common != (model.CommonIncident{Kind: aiops.WhatContainer, Count: 5}) {
		t.Errorf("查清 %d、一半在 %v 秒内好、最常见 %+v", week.Known7d, week.MedianSeconds, week.Common)
	}
}
