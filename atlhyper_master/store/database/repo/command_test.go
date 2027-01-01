package repo_test

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// 按动作清单与创建时间窗筛选（变更时间线取写指令用）
func TestCommandHistory_ListByActionsAndWindow(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	base := time.Date(2026, 11, 30, 5, 0, 0, 0, time.UTC)
	for i, c := range []struct {
		id, action string
		at         time.Time
	}{
		{"cmd-1", "scale", base},
		{"cmd-2", "get_logs", base.Add(time.Minute)},
		{"cmd-3", "restart", base.Add(2 * time.Minute)},
		{"cmd-4", "restart", base.Add(-time.Hour)},
	} {
		if err := db.Command.Create(ctx, &database.CommandHistory{
			CommandID: c.id, ClusterID: "c1", Source: "web", UserID: int64(i + 1), Action: c.action,
			TargetKind: "Deployment", TargetNamespace: "shop", TargetName: "checkout", Params: "{}", Status: "success", CreatedAt: c.at,
		}); err != nil {
			t.Fatal(err)
		}
	}
	opts := database.CommandQueryOpts{ClusterID: "c1", Actions: []string{"scale", "restart"}, Since: base, Until: base.Add(time.Hour), Limit: 10}
	got, err := db.Command.List(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].CommandID != "cmd-3" || got[1].CommandID != "cmd-1" {
		ids := []string{}
		for _, c := range got {
			ids = append(ids, c.CommandID)
		}
		t.Errorf("got %v", ids)
	}
	if n, err := db.Command.Count(ctx, opts); err != nil || n != 2 {
		t.Errorf("count %d err %v", n, err)
	}
	byTarget := opts
	byTarget.TargetKind, byTarget.TargetNamespace, byTarget.TargetName = "deployment", "shop", "checkout"
	if n, _ := db.Command.Count(ctx, byTarget); n != 2 {
		t.Errorf("按目标（类型不分大小写）：%d", n)
	}
	byTarget.TargetName = "catalog"
	if n, _ := db.Command.Count(ctx, byTarget); n != 0 {
		t.Errorf("别的目标不该算进来：%d", n)
	}
}
