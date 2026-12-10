package repo_test

import (
	"context"
	"testing"

	"AtlHyper/atlhyper_master_v2/database"
)

// 读缓存单独记：不进输入用量；改上限（整行重写）不丢；跨日只清日的、跨月清月的
func TestAIRoleBudget_CacheReadCountedSeparately(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.AIRoleBudget.IncrementUsage(ctx, "chat", database.AIBudgetUsage{InputTokens: 100, OutputTokens: 20, CacheReadTokens: 5000}); err != nil {
		t.Fatal(err)
	}
	get := func() *database.AIRoleBudget {
		t.Helper()
		b, err := db.AIRoleBudget.Get(ctx, "chat")
		if err != nil || b == nil {
			t.Fatalf("读预算：%v %v", b, err)
		}
		return b
	}
	b := get()
	if b.DailyInputTokensUsed != 100 || b.MonthlyInputTokensUsed != 100 || b.DailyOutputTokensUsed != 20 || b.DailyCallsUsed != 1 ||
		b.DailyCacheReadTokensUsed != 5000 || b.MonthlyCacheReadTokensUsed != 5000 {
		t.Fatalf("记账后：%+v", b)
	}

	b.DailyInputTokenLimit = 10_000
	if err := db.AIRoleBudget.Upsert(ctx, b); err != nil {
		t.Fatal(err)
	}
	if b = get(); b.DailyCacheReadTokensUsed != 5000 || b.MonthlyCacheReadTokensUsed != 5000 || b.DailyInputTokenLimit != 10_000 {
		t.Fatalf("改上限后读缓存应还在：%+v", b)
	}

	if err := db.AIRoleBudget.ResetDailyUsage(ctx, "chat"); err != nil {
		t.Fatal(err)
	}
	if b = get(); b.DailyCacheReadTokensUsed != 0 || b.MonthlyCacheReadTokensUsed != 5000 {
		t.Fatalf("跨日只清日的：%+v", b)
	}
	if err := db.AIRoleBudget.ResetMonthlyUsage(ctx, "chat"); err != nil {
		t.Fatal(err)
	}
	if b = get(); b.MonthlyCacheReadTokensUsed != 0 {
		t.Fatalf("跨月清月的：%+v", b)
	}
}
