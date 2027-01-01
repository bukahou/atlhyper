package repo_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// 新建带第一步；状态迁移只在当前状态对得上时生效并追加一步；按事件 / 状态筛；同一对象的进行中计数
func TestActionPlans(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 1, 5, 0, 0, 0, time.UTC)
	p := &database.ActionPlan{ID: "plan-1", ClusterID: "c1", IncidentID: "inc-1", Source: "investigation", ReportID: 7, Title: "调大内存",
		ChangeJSON: `{"kind":"set_resources"}`, CriteriaJSON: "[]", WatchSeconds: 600, Reversible: true, Status: "proposed",
		TargetKey: "data/deployment/db", CreatedAt: at, UpdatedAt: at}
	if err := db.ActionPlans.Create(ctx, p, database.ActionPlanStep{At: at, Status: "proposed", Actor: "atlhyper"}); err != nil {
		t.Fatal(err)
	}
	got, err := db.ActionPlans.Get(ctx, "plan-1")
	if err != nil || got == nil || got.Title != "调大内存" || !got.Reversible || got.ReportID != 7 || !got.ApprovedAt.IsZero() {
		t.Fatalf("读回：%+v %v", got, err)
	}
	if none, _ := db.ActionPlans.Get(ctx, "nope"); none != nil {
		t.Error("没有的方案应为 nil")
	}

	got.Status, got.ApprovedBy, got.ApprovedAt, got.UpdatedAt, got.BeforeJSON = "executing", "alice", at.Add(time.Minute), at.Add(time.Minute), `{"kind":"set_resources","limits":{"memory":"512Mi"}}`
	ok, err := db.ActionPlans.Transition(ctx, got, "proposed", database.ActionPlanStep{At: at.Add(time.Minute), Status: "executing", Actor: "alice", CommandID: "cmd-1"})
	if err != nil || !ok {
		t.Fatalf("迁移：%v %v", ok, err)
	}
	if ok, _ := db.ActionPlans.Transition(ctx, got, "proposed", database.ActionPlanStep{At: at, Status: "executing", Actor: "bob"}); ok {
		t.Error("状态已经变了，第二次迁移不该生效")
	}
	steps, _ := db.ActionPlans.Steps(ctx, "plan-1")
	if len(steps) != 2 || steps[1].Seq != 2 || steps[1].CommandID != "cmd-1" || steps[1].Actor != "alice" {
		t.Errorf("步骤：%+v", steps)
	}
	again, _ := db.ActionPlans.Get(ctx, "plan-1")
	if again.ApprovedBy != "alice" || again.BeforeJSON == "" || !again.ApprovedAt.Equal(at.Add(time.Minute)) {
		t.Errorf("迁移带上的字段：%+v", again)
	}

	if n, _ := db.ActionPlans.CountActive(ctx, "c1", "data/deployment/db", []string{"executing", "watching"}); n != 1 {
		t.Errorf("进行中的计数：%d", n)
	}
	list, _ := db.ActionPlans.List(ctx, database.ActionPlanQuery{ClusterID: "c1", IncidentID: "inc-1", Statuses: []string{"executing"}})
	if len(list) != 1 {
		t.Errorf("筛选：%d", len(list))
	}
	if list, _ := db.ActionPlans.List(ctx, database.ActionPlanQuery{IncidentID: "inc-2"}); len(list) != 0 {
		t.Errorf("别的事件：%d", len(list))
	}
	if list, _ := db.ActionPlans.List(ctx, database.ActionPlanQuery{IncidentIDs: []string{"inc-2", "inc-1"}, Statuses: []string{"executing"}}); len(list) != 1 {
		t.Errorf("挂在几起事件之一上：%d", len(list))
	}
	if list, _ := db.ActionPlans.List(ctx, database.ActionPlanQuery{IncidentIDs: []string{"inc-2", "inc-3"}}); len(list) != 0 {
		t.Errorf("几起都不是：%d", len(list))
	}
}

// 两个方案同一对象：第一个迁到进行中后，第二个再迁到进行中由数据库约束挡下（并发批准的兜底）
func TestActionPlans_InflightUniquePerTarget(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 1, 5, 0, 0, 0, time.UTC)
	for _, id := range []string{"a", "b"} {
		p := &database.ActionPlan{ID: id, ClusterID: "c1", Source: "investigation", Title: id, ChangeJSON: "{}", CriteriaJSON: "[]",
			WatchSeconds: 600, Status: "proposed", TargetKey: "data/deployment/db", CreatedAt: at, UpdatedAt: at}
		if err := db.ActionPlans.Create(ctx, p, database.ActionPlanStep{At: at, Status: "proposed", Actor: "x"}); err != nil {
			t.Fatal(err)
		}
	}
	a, _ := db.ActionPlans.Get(ctx, "a")
	a.Status = "executing"
	if ok, err := db.ActionPlans.Transition(ctx, a, "proposed", database.ActionPlanStep{At: at, Status: "executing", Actor: "alice"}); !ok || err != nil {
		t.Fatalf("第一个：%v %v", ok, err)
	}
	b, _ := db.ActionPlans.Get(ctx, "b")
	b.Status = "executing"
	if _, err := db.ActionPlans.Transition(ctx, b, "proposed", database.ActionPlanStep{At: at, Status: "executing", Actor: "bob"}); !errors.Is(err, database.ErrActionPlanTargetBusy) {
		t.Errorf("第二个应被挡下：%v", err)
	}
}

// 变更时间线读方案步骤：一条查询按集群、对象、状态、时间窗取，带上方案的对象、改动与批准人；不受「最新 100 份方案」限制
func TestActionPlans_StepsBetween(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	t0 := time.Date(2026, 12, 1, 5, 0, 0, 0, time.UTC)
	mk := func(id, cluster, target string, created time.Time, steps ...database.ActionPlanStep) {
		p := &database.ActionPlan{ID: id, ClusterID: cluster, Source: "investigation", Title: id, ChangeJSON: `{"kind":"scale"}`, CriteriaJSON: "[]",
			WatchSeconds: 600, Status: "proposed", TargetKey: target, CreatedAt: created, UpdatedAt: created}
		if err := db.ActionPlans.Create(ctx, p, database.ActionPlanStep{At: created, Status: "proposed", Actor: "atlhyper"}); err != nil {
			t.Fatal(err)
		}
		prev := "proposed"
		for _, st := range steps {
			p.Status, p.ApprovedBy = st.Status, "alice"
			if ok, err := db.ActionPlans.Transition(ctx, p, prev, st); !ok || err != nil {
				t.Fatalf("%s → %s：%v %v", id, st.Status, ok, err)
			}
			prev = st.Status
		}
	}
	// 最早的一份方案，后面再建 100 份更新的：它的执行仍要读得到
	mk("old", "c1", "shop/deployment/web", t0,
		database.ActionPlanStep{At: t0.Add(time.Minute), Status: "executing", Actor: "alice", CommandID: "cmd-old"},
		database.ActionPlanStep{At: t0.Add(2 * time.Minute), Status: "watching", Actor: "atlhyper", CommandID: "cmd-old"},
		database.ActionPlanStep{At: t0.Add(10 * time.Minute), Status: "rolling_back", Actor: "atlhyper"},
		database.ActionPlanStep{At: t0.Add(11 * time.Minute), Status: "rolled_back", Actor: "atlhyper", CommandID: "cmd-old-rb"})
	for i := 0; i < 100; i++ {
		mk(fmt.Sprintf("new-%03d", i), "c1", "shop/deployment/api", t0.Add(time.Hour+time.Duration(i)*time.Second))
	}
	mk("other-cluster", "c2", "shop/deployment/web", t0,
		database.ActionPlanStep{At: t0.Add(time.Minute), Status: "executing", Actor: "alice", CommandID: "cmd-c2"},
		database.ActionPlanStep{At: t0.Add(2 * time.Minute), Status: "watching", Actor: "atlhyper", CommandID: "cmd-c2"})

	q := database.ActionPlanStepQuery{ClusterID: "c1", Statuses: []string{"watching", "rolled_back"}, Since: t0, Until: t0.Add(2 * time.Hour), Limit: 50}
	rows, total, err := db.ActionPlans.StepsBetween(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || len(rows) != 2 {
		t.Fatalf("应只有 old 的观察与改回两步：total %d %+v", total, rows)
	}
	if rows[0].Status != "rolled_back" || rows[1].Status != "watching" || rows[1].PlanID != "old" || rows[1].TargetKey != "shop/deployment/web" ||
		rows[1].ChangeJSON != `{"kind":"scale"}` || rows[1].ApprovedBy != "alice" || !rows[1].At.Equal(t0.Add(2*time.Minute)) {
		t.Errorf("新的在前、带方案字段：%+v", rows)
	}

	only := q
	only.Statuses = []string{"watching"}
	if rows, total, _ := db.ActionPlans.StepsBetween(ctx, only); total != 1 || len(rows) != 1 || rows[0].Status != "watching" {
		t.Errorf("只要观察：%d %+v", total, rows)
	}
	other := q
	other.TargetKey = "shop/deployment/api"
	if rows, total, _ := db.ActionPlans.StepsBetween(ctx, other); total != 0 || len(rows) != 0 {
		t.Errorf("按对象筛：%d %+v", total, rows)
	}
	window := q
	window.Since, window.Until = t0.Add(5*time.Minute), t0.Add(11*time.Minute)
	if rows, total, _ := db.ActionPlans.StepsBetween(ctx, window); total != 0 || len(rows) != 0 {
		t.Errorf("时间窗左闭右开：%d %+v", total, rows)
	}
	limited := q
	limited.Limit = 1
	if rows, total, _ := db.ActionPlans.StepsBetween(ctx, limited); total != 2 || len(rows) != 1 || rows[0].Status != "rolled_back" {
		t.Errorf("条数上限只截行、不截总数：%d %+v", total, rows)
	}

	ids, err := db.ActionPlans.PlanCommandIDs(ctx, []string{"cmd-old", "cmd-old-rb", "cmd-c2", "manual-1"})
	if err != nil {
		t.Fatal(err)
	}
	if !ids["cmd-old"] || !ids["cmd-old-rb"] || !ids["cmd-c2"] || ids["manual-1"] || len(ids) != 3 {
		t.Errorf("哪些指令是方案下发的：%v", ids)
	}
	if ids, err := db.ActionPlans.PlanCommandIDs(ctx, nil); err != nil || len(ids) != 0 {
		t.Errorf("没有编号时不查：%v %v", ids, err)
	}
}
