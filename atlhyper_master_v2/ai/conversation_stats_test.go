package ai

import (
	"context"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
)

// 同一个对话同时有几次提问收尾：累计的 token 与工具次数一个都不丢，消息数按库里实有的算
func TestConversationStats_ConcurrentQuestionsAddUp(t *testing.T) {
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	ctx := context.Background()
	asked := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	conv := &database.AIConversation{UserID: 1, ClusterID: "c1", Title: "checkout 慢", CreatedAt: asked, UpdatedAt: asked}
	if err := db.AIConversation.Create(ctx, conv); err != nil {
		t.Fatal(err)
	}
	for _, role := range []string{"user", "assistant", "user"} {
		if err := db.AIMessage.Create(ctx, &database.AIMessage{ConversationID: conv.ID, Role: role, Content: "x", CreatedAt: asked}); err != nil {
			t.Fatal(err)
		}
	}
	s := &aiServiceImpl{convRepo: db.AIConversation, msgRepo: db.AIMessage}

	const questions = 20
	var wg sync.WaitGroup
	for range questions {
		wg.Go(func() { s.accumulateConversationStats(ctx, conv.ID, 100, 10, 2) })
	}
	wg.Wait()

	got, err := db.AIConversation.GetByID(ctx, conv.ID)
	if err != nil || got == nil {
		t.Fatal(err)
	}
	if got.TotalInputTokens != questions*100 || got.TotalOutputTokens != questions*10 || got.TotalToolCalls != questions*2 {
		t.Errorf("累计：输入 %d 输出 %d 工具 %d，应为 %d / %d / %d", got.TotalInputTokens, got.TotalOutputTokens, got.TotalToolCalls,
			questions*100, questions*10, questions*2)
	}
	if got.MessageCount != 3 {
		t.Errorf("消息数 %d，应为 3", got.MessageCount)
	}
	if !got.UpdatedAt.After(asked) || got.Title != conv.Title {
		t.Errorf("最后提问时刻应更新、标题不动：%v %q", got.UpdatedAt, got.Title)
	}
}
