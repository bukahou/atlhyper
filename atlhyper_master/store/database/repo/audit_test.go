package repo_test

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

func seedAudit(t *testing.T, db *database.DB, rows []database.AuditLog) {
	t.Helper()
	for i := range rows {
		if err := db.Audit.Create(context.Background(), &rows[i]); err != nil {
			t.Fatal(err)
		}
	}
}

// 运维操作写入的指令编号能原样读回；没有指令的记录为空
func TestAudit_CommandIDRoundTrip(t *testing.T) {
	db := openTestDB(t)
	now := time.Now().UTC()
	seedAudit(t, db, []database.AuditLog{
		{Timestamp: now, Action: "execute", Resource: "deployment", Method: "POST", Path: "/api/v2/ops/deployments/restart", StatusCode: 200, Success: true, CommandID: "cmd-42"},
		{Timestamp: now.Add(-time.Minute), Action: "login", Resource: "user", Method: "POST", Path: "/api/v2/user/login", StatusCode: 200, Success: true},
	})
	logs, err := db.Audit.List(context.Background(), database.AuditQueryOpts{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) != 2 {
		t.Fatalf("got %d rows, want 2", len(logs))
	}
	if logs[0].CommandID != "cmd-42" {
		t.Errorf("CommandID = %q, want cmd-42", logs[0].CommandID)
	}
	if logs[1].CommandID != "" {
		t.Errorf("CommandID = %q, want 空", logs[1].CommandID)
	}
}

// 对象原样读回；没有对象的为 nil
func TestAudit_TargetRoundTrip(t *testing.T) {
	db := openTestDB(t)
	now := time.Now().UTC()
	seedAudit(t, db, []database.AuditLog{
		{Timestamp: now, Action: "read", Resource: "secret", Method: "POST", Path: "/api/v2/ops/secrets/data", StatusCode: 200, Success: true,
			Target: &database.AuditTarget{Kind: "secret", Namespace: "data", Name: "db-auth"}},
		{Timestamp: now.Add(-time.Minute), Action: "update", Resource: "notify_policy", Method: "PUT", Path: "/api/v2/notify/policy", StatusCode: 200, Success: true},
	})
	logs, err := db.Audit.List(context.Background(), database.AuditQueryOpts{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) != 2 || logs[0].Target == nil || *logs[0].Target != (database.AuditTarget{Kind: "secret", Namespace: "data", Name: "db-auth"}) || logs[1].Target != nil {
		t.Errorf("%+v / %+v", logs[0].Target, logs[1].Target)
	}
}

// 列表与总数用同一份筛选条件：任何筛选下，总数都等于不分页时的条数
func TestAudit_CountMatchesListUnderEveryFilter(t *testing.T) {
	db := openTestDB(t)
	now := time.Now().UTC()
	seedAudit(t, db, []database.AuditLog{
		{Timestamp: now, Source: "web", Action: "execute", Resource: "deployment", Method: "POST", Path: "/a", StatusCode: 200, Success: true},
		{Timestamp: now.Add(-time.Hour), Source: "web", Action: "execute", Resource: "node", Method: "POST", Path: "/b", StatusCode: 500, Success: false},
		{Timestamp: now.Add(-2 * time.Hour), Source: "web", Action: "read", Resource: "secret", Method: "POST", Path: "/c", StatusCode: 200, Success: true},
		{Timestamp: now.Add(-3 * time.Hour), Source: "mcp", Action: "execute", Resource: "mcp_tool", Method: "POST", Path: "/d", StatusCode: 200, Success: true},
		{Timestamp: now.Add(-48 * time.Hour), Source: "web", Action: "login", Resource: "user", Method: "POST", Path: "/e", StatusCode: 401, Success: false},
		{Timestamp: now.Add(-49 * time.Hour), Source: "web", Action: "update", Resource: "notify_rule", Method: "PUT", Path: "/f", StatusCode: 200, Success: true},
	})
	yes, no := true, false
	cases := []struct {
		name string
		opts database.AuditQueryOpts
		want int
	}{
		{"全部", database.AuditQueryOpts{}, 6},
		{"来源", database.AuditQueryOpts{Source: "mcp"}, 1},
		{"动作", database.AuditQueryOpts{Action: "execute"}, 3},
		{"只看失败", database.AuditQueryOpts{Success: &no}, 2},
		{"只看成功", database.AuditQueryOpts{Success: &yes}, 4},
		{"只看操作", database.AuditQueryOpts{Kind: database.AuditKindOperation}, 4},
		{"只看读取", database.AuditQueryOpts{Kind: database.AuditKindRead}, 1},
		{"最近一天", database.AuditQueryOpts{Since: now.Add(-24 * time.Hour)}, 4},
		{"操作且失败", database.AuditQueryOpts{Kind: database.AuditKindOperation, Success: &no}, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ctx := context.Background()
			logs, err := db.Audit.List(ctx, c.opts)
			if err != nil {
				t.Fatal(err)
			}
			total, err := db.Audit.Count(ctx, c.opts)
			if err != nil {
				t.Fatal(err)
			}
			if len(logs) != c.want || int(total) != c.want {
				t.Errorf("List = %d, Count = %d, want %d", len(logs), total, c.want)
			}
		})
	}
}

// 下发了指令的记录带上指令的执行状态；「只看失败」包括请求被接受、指令却执行失败或超时的
func TestAudit_CommandStatusAndFailedFilter(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	now := time.Now().UTC()
	for _, c := range []struct{ id, status string }{{"cmd-ok", "success"}, {"cmd-bad", "failed"}, {"cmd-slow", "timeout"}, {"cmd-run", "running"}} {
		if err := db.Command.Create(ctx, &database.CommandHistory{CommandID: c.id, ClusterID: "c1", Source: "web", Action: "restart", Status: c.status, CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	seedAudit(t, db, []database.AuditLog{
		{Timestamp: now, Action: "execute", Resource: "deployment", Method: "POST", Path: "/a", StatusCode: 200, Success: true, CommandID: "cmd-ok"},
		{Timestamp: now.Add(-time.Minute), Action: "execute", Resource: "deployment", Method: "POST", Path: "/b", StatusCode: 200, Success: true, CommandID: "cmd-bad"},
		{Timestamp: now.Add(-2 * time.Minute), Action: "execute", Resource: "deployment", Method: "POST", Path: "/c", StatusCode: 200, Success: true, CommandID: "cmd-slow"},
		{Timestamp: now.Add(-3 * time.Minute), Action: "execute", Resource: "deployment", Method: "POST", Path: "/d", StatusCode: 200, Success: true, CommandID: "cmd-run"},
		{Timestamp: now.Add(-4 * time.Minute), Action: "login", Resource: "user", Method: "POST", Path: "/e", StatusCode: 401, Success: false},
		{Timestamp: now.Add(-5 * time.Minute), Action: "update", Resource: "notify_rule", Method: "PUT", Path: "/f", StatusCode: 200, Success: true},
	})
	all, err := db.Audit.List(ctx, database.AuditQueryOpts{})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, l := range all {
		got[l.Path] = l.CommandStatus
	}
	want := map[string]string{"/a": "success", "/b": "failed", "/c": "timeout", "/d": "running", "/e": "", "/f": ""}
	for p, w := range want {
		if got[p] != w {
			t.Errorf("%s 的指令状态 %q，应为 %q", p, got[p], w)
		}
	}
	yes, no := true, false
	for _, c := range []struct {
		name  string
		opts  database.AuditQueryOpts
		paths []string
	}{
		{"只看失败", database.AuditQueryOpts{Success: &no}, []string{"/b", "/c", "/e"}},
		{"只看成功", database.AuditQueryOpts{Success: &yes}, []string{"/a", "/d", "/f"}},
	} {
		logs, err := db.Audit.List(ctx, c.opts)
		if err != nil {
			t.Fatal(err)
		}
		total, _ := db.Audit.Count(ctx, c.opts)
		var paths []string
		for _, l := range logs {
			paths = append(paths, l.Path)
		}
		if len(paths) != len(c.paths) || int(total) != len(c.paths) {
			t.Errorf("%s：%v（总数 %d），应为 %v", c.name, paths, total, c.paths)
			continue
		}
		for i := range paths {
			if paths[i] != c.paths[i] {
				t.Errorf("%s：%v，应为 %v", c.name, paths, c.paths)
				break
			}
		}
	}
}

// 指令结果未知（可能已执行、结果没记下来）：「只看失败」里有它（要人去看），「只看成功」里没有
func TestAudit_UnknownCommandIsNotSuccess(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	now := time.Now().UTC()
	if err := db.Command.Create(ctx, &database.CommandHistory{CommandID: "cmd-lost", ClusterID: "c1", Source: "web", Action: "restart", Status: "unknown", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	seedAudit(t, db, []database.AuditLog{{Timestamp: now, Action: "execute", Resource: "deployment", Method: "POST", Path: "/lost", StatusCode: 200, Success: true, CommandID: "cmd-lost"}})
	yes, no := true, false
	for _, c := range []struct {
		name string
		opts database.AuditQueryOpts
		want int
	}{{"只看失败", database.AuditQueryOpts{Success: &no}, 1}, {"只看成功", database.AuditQueryOpts{Success: &yes}, 0}} {
		logs, err := db.Audit.List(ctx, c.opts)
		if err != nil {
			t.Fatal(err)
		}
		if total, _ := db.Audit.Count(ctx, c.opts); len(logs) != c.want || int(total) != c.want {
			t.Errorf("%s：%d 条（总数 %d），应为 %d", c.name, len(logs), total, c.want)
		}
	}
}

// 请求本身 200、处理函数说没成（方案批准后指令没能下发）、不带指令号：「只看失败」里有它，「只看成功」里没有
func TestAudit_FailedOutcomeWithoutCommandInFailedFilter(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	now := time.Now().UTC()
	seedAudit(t, db, []database.AuditLog{
		{Timestamp: now, Action: "approve", Resource: "plan", Method: "POST", Path: "/api/v2/plans/p1/approve", StatusCode: 200, Success: false},
		{Timestamp: now.Add(-time.Minute), Action: "approve", Resource: "plan", Method: "POST", Path: "/api/v2/plans/p2/approve", StatusCode: 200, Success: true},
	})
	yes, no := true, false
	for _, c := range []struct {
		name string
		opts database.AuditQueryOpts
		want string
	}{
		{"只看失败", database.AuditQueryOpts{Success: &no}, "/api/v2/plans/p1/approve"},
		{"只看成功", database.AuditQueryOpts{Success: &yes}, "/api/v2/plans/p2/approve"},
	} {
		logs, err := db.Audit.List(ctx, c.opts)
		if err != nil {
			t.Fatal(err)
		}
		if len(logs) != 1 || logs[0].Path != c.want {
			t.Errorf("%s：%+v，应只有 %s", c.name, logs, c.want)
		}
	}
}
