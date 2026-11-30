package repo_test

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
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
