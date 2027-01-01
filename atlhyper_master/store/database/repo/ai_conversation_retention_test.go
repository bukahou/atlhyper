package repo_test

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// 对话按最后一次提问（updated_at）算保留期：到期的连同消息一起删，还在用的（新建得早、最近还问过）不删
func TestAIConversation_DeleteInactiveBefore(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	old := &database.AIConversation{UserID: 1, ClusterID: "c1", Title: "久没问", CreatedAt: now.Add(-400 * 24 * time.Hour), UpdatedAt: now.Add(-200 * 24 * time.Hour)}
	used := &database.AIConversation{UserID: 1, ClusterID: "c1", Title: "建得早、最近还问", CreatedAt: now.Add(-400 * 24 * time.Hour), UpdatedAt: now.Add(-time.Hour)}
	for _, c := range []*database.AIConversation{old, used} {
		if err := db.AIConversation.Create(ctx, c); err != nil {
			t.Fatal(err)
		}
		if err := db.AIMessage.Create(ctx, &database.AIMessage{ConversationID: c.ID, Role: "user", Content: "q", CreatedAt: c.UpdatedAt}); err != nil {
			t.Fatal(err)
		}
	}
	n, err := db.AIConversation.DeleteInactiveBefore(ctx, now.Add(-180*24*time.Hour))
	if err != nil || n != 1 {
		t.Fatalf("删 1 个对话：%d %v", n, err)
	}
	if c, _ := db.AIConversation.GetByID(ctx, old.ID); c != nil {
		t.Errorf("久没问的删掉")
	}
	if msgs, _ := db.AIMessage.ListByConversation(ctx, old.ID); len(msgs) != 0 {
		t.Errorf("消息一起删：%d", len(msgs))
	}
	if c, _ := db.AIConversation.GetByID(ctx, used.ID); c == nil {
		t.Errorf("最近还问过的不删")
	}
	if msgs, _ := db.AIMessage.ListByConversation(ctx, used.ID); len(msgs) != 1 {
		t.Errorf("留下的对话消息还在：%d", len(msgs))
	}
}
