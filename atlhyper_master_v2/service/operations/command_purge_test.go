package operations

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
	"AtlHyper/model_v3/command"
)

// 过了保留期的指令历史照清，没结束的方案（待批准、执行、观察、改回去中）下发过的留着：接手时要按它核对上一条指令，
// 清掉了会被当成没发过、再下发一次。方案结束后照常清
func TestPurgeHistory_KeepsCommandsOfOpenPlans(t *testing.T) {
	ctx := context.Background()
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	old := now.Add(-100 * 24 * time.Hour)

	record := func(id string, at time.Time) {
		t.Helper()
		if err := db.Command.Create(ctx, &database.CommandHistory{CommandID: id, ClusterID: "c1", Source: "web", Action: command.ActionSetResources, Status: command.StatusSuccess, CreatedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	plan := func(id, status string, commands ...string) {
		t.Helper()
		row := &database.ActionPlan{ID: id, ClusterID: "c1", Source: model.PlanSourceManual, ChangeJSON: "{}", CriteriaJSON: "[]", Status: status, TargetKey: "shop/deployment/" + id, CreatedAt: old, UpdatedAt: old}
		if err := db.ActionPlans.Create(ctx, row, database.ActionPlanStep{At: old, Status: model.PlanProposed}); err != nil {
			t.Fatal(err)
		}
		for _, cmd := range commands {
			record(cmd, old)
			if ok, err := db.ActionPlans.Transition(ctx, row, status, database.ActionPlanStep{At: old, Status: status, CommandID: cmd}); !ok || err != nil {
				t.Fatal(ok, err)
			}
		}
	}
	plan("executing", model.PlanExecuting, "cmd-exec")
	plan("watching", model.PlanWatching, "cmd-watch")
	plan("rolling-back", model.PlanRollingBack, "cmd-forward", "cmd-back") // 前后几条都留：判断有没有执行回执时都要看
	plan("done", model.PlanSucceeded, "cmd-done")
	plan("rolled-back", model.PlanRolledBack, "cmd-rolled")
	record("cmd-by-hand", old)
	record("cmd-recent", now.Add(-time.Hour))

	svc := NewCommandService(&mockProducer{}, db.Command, presenceStub{})
	n, err := svc.PurgeHistoryBefore(ctx, now.Add(-90*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"cmd-exec": true, "cmd-watch": true, "cmd-forward": true, "cmd-back": true, "cmd-recent": true, "cmd-done": false, "cmd-rolled": false, "cmd-by-hand": false}
	for id, kept := range want {
		got, err := db.Command.GetByCommandID(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if (got != nil) != kept {
			t.Errorf("%s：留着=%v，要 %v", id, got != nil, kept)
		}
	}
	if n != 3 {
		t.Errorf("清了 %d 条，要 3 条", n)
	}
}
