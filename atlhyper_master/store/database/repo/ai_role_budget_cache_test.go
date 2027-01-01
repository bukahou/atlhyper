package repo_test

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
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

	now := time.Now()
	if reset, err := db.AIRoleBudget.ResetDailyUsage(ctx, "chat", now, now); err != nil || !reset {
		t.Fatalf("跨日清零：reset=%v err=%v", reset, err)
	}
	if b = get(); b.DailyCacheReadTokensUsed != 0 || b.MonthlyCacheReadTokensUsed != 5000 {
		t.Fatalf("跨日只清日的：%+v", b)
	}
	if reset, err := db.AIRoleBudget.ResetMonthlyUsage(ctx, "chat", now, now); err != nil || !reset {
		t.Fatalf("跨月清零：reset=%v err=%v", reset, err)
	}
	if b = get(); b.MonthlyCacheReadTokensUsed != 0 {
		t.Fatalf("跨月清月的：%+v", b)
	}
}

// 清零带周期条件：库里记的上次重置已在本期（不早于 periodStart）时不动，返回 false；早于本期才清
func TestAIRoleBudget_ResetOnlyWhenPeriodPassed(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	dayStart := time.Date(2026, 11, 19, 0, 0, 0, 0, time.UTC)
	monthStart := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	resetToday := dayStart.Add(time.Hour)
	if err := db.AIRoleBudget.Upsert(ctx, &database.AIRoleBudget{
		Role: "chat", DailyCallsUsed: 3, DailyInputTokensUsed: 30, DailyResetAt: &resetToday,
		MonthlyCallsUsed: 9, MonthlyInputTokensUsed: 90, MonthlyResetAt: &monthStart,
		AutoTriggerMinSeverity: "off", AutoTriggerMode: "auto", UpdatedAt: resetToday,
	}); err != nil {
		t.Fatal(err)
	}
	now := dayStart.Add(3 * time.Hour)
	if reset, err := db.AIRoleBudget.ResetDailyUsage(ctx, "chat", dayStart, now); err != nil || reset {
		t.Fatalf("本日已重置过：reset=%v err=%v，want false", reset, err)
	}
	if reset, err := db.AIRoleBudget.ResetMonthlyUsage(ctx, "chat", monthStart, now); err != nil || reset {
		t.Fatalf("本月已重置过（恰好在月初）：reset=%v err=%v，want false", reset, err)
	}
	b, err := db.AIRoleBudget.Get(ctx, "chat")
	if err != nil || b.DailyCallsUsed != 3 || b.MonthlyCallsUsed != 9 || !b.DailyResetAt.Equal(resetToday) {
		t.Fatalf("本期用量不应被清：%+v %v", b, err)
	}

	nextDay := dayStart.Add(24 * time.Hour)
	later := nextDay.Add(time.Minute)
	if reset, err := db.AIRoleBudget.ResetDailyUsage(ctx, "chat", nextDay, later); err != nil || !reset {
		t.Fatalf("跨日：reset=%v err=%v，want true", reset, err)
	}
	if reset, err := db.AIRoleBudget.ResetDailyUsage(ctx, "chat", nextDay, later.Add(time.Minute)); err != nil || reset {
		t.Fatalf("同一天第二次：reset=%v err=%v，want false", reset, err)
	}
	b, _ = db.AIRoleBudget.Get(ctx, "chat")
	if b.DailyCallsUsed != 0 || b.DailyInputTokensUsed != 0 || b.MonthlyCallsUsed != 9 || !b.DailyResetAt.Equal(later) {
		t.Fatalf("跨日只清日的、重置时间记为这次：%+v", b)
	}
}
