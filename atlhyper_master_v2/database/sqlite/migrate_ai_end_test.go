package sqlite

import (
	"context"
	"testing"
	"time"

	"github.com/pressly/goose/v3"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/database/sqlite/schema"
)

// 第 69 版已有的回答迁移后读出来与以前一样（没有结束原因、没有「没存上」）；新列可写可读；空库也有新列
func TestMigrate_AIMessageEnd_ExistingV69Database(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, db, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 69); err != nil {
		t.Fatalf("迁到第 69 版: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO ai_conversations (id, user_id, cluster_id, title, created_at, updated_at)
		VALUES (1, 1, 'cluster-a', '为什么慢', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO ai_messages (conversation_id, role, content, refs, created_at)
		VALUES (1, 'assistant', '旧的回答', '', '2026-12-01T00:00:01Z')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if got, want := schemaVersion(t, db), latestVersion(t); got != want {
		t.Errorf("版本 = %d, want %d", got, want)
	}

	d := &aiMessageDialect{}
	query, args := d.Insert(&database.AIMessage{ConversationID: 1, Role: "assistant", Content: "被截断的回答",
		EndReason: "output_truncated", HistoryIncomplete: true, CreatedAt: time.Date(2026, 12, 1, 0, 0, 2, 0, time.UTC)})
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatalf("新列可写：%v", err)
	}
	query, args = d.SelectByConversation(1)
	rows, err := db.Query(query, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []*database.AIMessage
	for rows.Next() {
		m, err := d.ScanRow(rows)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, m)
	}
	if len(got) != 2 {
		t.Fatalf("两条：%d", len(got))
	}
	if got[0].Content != "旧的回答" || got[0].EndReason != "" || got[0].HistoryIncomplete {
		t.Errorf("以前的回答读出来与以前一样：%+v", got[0])
	}
	if got[1].EndReason != "output_truncated" || !got[1].HistoryIncomplete {
		t.Errorf("新存的回答带结束原因与没存上：%+v", got[1])
	}

	fresh := openTestDB(t)
	if err := migrate(fresh); err != nil {
		t.Fatalf("空库: %v", err)
	}
	if _, err := fresh.Exec(`SELECT end_reason, history_incomplete FROM ai_messages`); err != nil {
		t.Errorf("空库也有新列：%v", err)
	}
}
