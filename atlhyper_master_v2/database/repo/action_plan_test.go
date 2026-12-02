package repo_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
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
