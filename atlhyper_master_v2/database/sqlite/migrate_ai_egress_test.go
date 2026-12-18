package sqlite

import (
	"database/sql"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

// 第 45 版：ai_messages 加出口遮挡与收窄的计数两列。已有的行为空串；空库与第 44 版的已有库都能写进、读回
func TestMigrate_AIMessageEgress(t *testing.T) {
	t.Parallel()
	existing := upTo(t, 44)
	execAll(t, existing,
		`INSERT INTO ai_conversations (id, user_id, cluster_id, title, created_at, updated_at) VALUES (1, 7, 'c1', 't', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`,
		`INSERT INTO ai_messages (id, conversation_id, role, content, created_at, view_permission, sensitivity, access_label, withheld_reason) VALUES
			(1, 1, 'tool', '{"callId":"a","name":"query_logs","content":"旧"}', '2026-12-01T00:00:00Z', 'logs.read', 'S1', 'logs', '')`)
	if err := migrate(existing); err != nil {
		t.Fatalf("从第 44 版升级: %v", err)
	}
	if got := scalar(t, existing, `SELECT redactions || '|' || narrowed FROM ai_messages WHERE id = 1`); got != "|" {
		t.Errorf("旧行应为空串：%q", got)
	}
	fresh := openTestDB(t)
	if err := migrate(fresh); err != nil {
		t.Fatalf("空库: %v", err)
	}
	execAll(t, fresh, `INSERT INTO ai_conversations (id, user_id, cluster_id, title, created_at, updated_at) VALUES (1, 7, 'c1', 't', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`)
	d := &aiMessageDialect{}
	for name, db := range map[string]*sql.DB{"第 44 版的已有库": existing, "空库": fresh} {
		q, args := d.Insert(&database.AIMessage{ConversationID: 1, Role: "tool", Content: `{"callId":"n","name":"query_logs","content":"新"}`,
			ViewPermission: "logs.read", Sensitivity: "S1", AccessLabel: "logs",
			Redactions: `[{"kind":"url_userinfo","count":1}]`, Narrowed: `{"attributes":3}`, CreatedAt: time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)})
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("%s：写不进：%v", name, err)
		}
		q, args = d.SelectByConversation(1)
		rows, err := db.Query(q, args...)
		if err != nil {
			t.Fatal(err)
		}
		var last *database.AIMessage
		for rows.Next() {
			if last, err = d.ScanRow(rows); err != nil {
				t.Fatal(err)
			}
		}
		rows.Close()
		if last == nil || last.Redactions != `[{"kind":"url_userinfo","count":1}]` || last.Narrowed != `{"attributes":3}` {
			t.Errorf("%s：读回 %+v", name, last)
		}
	}
}
