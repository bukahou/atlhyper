package budget

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
)

func openBudgetDB(t *testing.T) *database.DB {
	t.Helper()
	db, err := database.NewDatabase(database.Config{Type: "sqlite", Path: filepath.Join(t.TempDir(), "budget.db")}, sqlite.NewDialect())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Conn.Close() })
	repo.Init(db, sqlite.NewDialect())
	return db
}

// interleavedRepo 第一次 Get 读完、返回之前先跑 between（模拟另一次读取插在中间做完）
type interleavedRepo struct {
	database.AIRoleBudgetRepository
	between func()
}

func (r *interleavedRepo) Get(ctx context.Context, role string) (*database.AIRoleBudget, error) {
	b, err := r.AIRoleBudgetRepository.Get(ctx, role)
	if r.between != nil {
		run := r.between
		r.between = nil
		run()
	}
	return b, err
}

const ledgerRole = "background"

// seedYesterday 账本上次重置在 25 小时前（前一天），当月已经用了一些
func seedYesterday(t *testing.T, db *database.DB, now time.Time) {
	t.Helper()
	dailyReset := now.Add(-25 * time.Hour)
	monthlyReset := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	if err := db.AIRoleBudget.Upsert(context.Background(), &database.AIRoleBudget{
		Role:           ledgerRole,
		DailyCallLimit: 1, DailyCallsUsed: 1, DailyInputTokensUsed: 500, DailyResetAt: &dailyReset,
		MonthlyCallLimit: 100, MonthlyCallsUsed: 7, MonthlyInputTokensUsed: 3000, MonthlyResetAt: &monthlyReset,
		AutoTriggerMinSeverity: "critical", AutoTriggerMode: "auto", UpdatedAt: dailyReset,
	}); err != nil {
		t.Fatal(err)
	}
}

func readBudget(t *testing.T, db *database.DB) *database.AIRoleBudget {
	t.Helper()
	b, err := db.AIRoleBudget.Get(context.Background(), ledgerRole)
	if err != nil || b == nil {
		t.Fatalf("read budget: %v %v", b, err)
	}
	return b
}

// 两次读取交错：B 先完成跨日清零并记了一次，A 再按自己读到的旧记录清零 —— 当天的用量不能被抹掉
func TestCurrent_InterleavedRolloverKeepsTodaysUsage(t *testing.T) {
	now := time.Date(2026, 11, 19, 3, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	db := openBudgetDB(t)
	seedYesterday(t, db, now)
	ctx := context.Background()

	ledgerB := &Ledger{repo: db.AIRoleBudget, now: clock}
	ledgerA := &Ledger{repo: &interleavedRepo{AIRoleBudgetRepository: db.AIRoleBudget, between: func() {
		if _, err := ledgerB.Current(ctx, ledgerRole); err != nil {
			t.Fatal(err)
		}
		if err := db.AIRoleBudget.IncrementUsage(ctx, ledgerRole, database.AIBudgetUsage{InputTokens: 20}); err != nil {
			t.Fatal(err)
		}
	}}, now: clock}

	got, err := ledgerA.Current(ctx, ledgerRole)
	if err != nil {
		t.Fatal(err)
	}
	stored := readBudget(t, db)
	if stored.DailyCallsUsed != 1 || stored.DailyInputTokensUsed != 20 {
		t.Errorf("stored daily usage = %d calls / %d input, want 1 / 20 (today's call kept)", stored.DailyCallsUsed, stored.DailyInputTokensUsed)
	}
	if stored.MonthlyCallsUsed != 8 || stored.MonthlyInputTokensUsed != 3020 {
		t.Errorf("stored monthly usage = %d calls / %d input, want 8 / 3020", stored.MonthlyCallsUsed, stored.MonthlyInputTokensUsed)
	}
	if got.DailyCallsUsed != 1 || got.DailyInputTokensUsed != 20 {
		t.Errorf("returned daily usage = %d calls / %d input, want 1 / 20", got.DailyCallsUsed, got.DailyInputTokensUsed)
	}
	if HasRemaining(got) {
		t.Error("daily limit 1 already used today: HasRemaining should be false")
	}
}

// 跨月同理：另一次读取已经完成跨月清零并记了一次，后到的清零不抹掉
func TestCurrent_InterleavedMonthlyRolloverKeepsUsage(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 30, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	db := openBudgetDB(t)
	seedYesterday(t, db, now) // 日与月都在上一期（11 月）
	lastMonth := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	b := readBudget(t, db)
	b.MonthlyResetAt = &lastMonth
	if err := db.AIRoleBudget.Upsert(context.Background(), b); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	ledgerB := &Ledger{repo: db.AIRoleBudget, now: clock}
	ledgerA := &Ledger{repo: &interleavedRepo{AIRoleBudgetRepository: db.AIRoleBudget, between: func() {
		if _, err := ledgerB.Current(ctx, ledgerRole); err != nil {
			t.Fatal(err)
		}
		if err := db.AIRoleBudget.IncrementUsage(ctx, ledgerRole, database.AIBudgetUsage{InputTokens: 20}); err != nil {
			t.Fatal(err)
		}
	}}, now: clock}
	got, err := ledgerA.Current(ctx, ledgerRole)
	if err != nil {
		t.Fatal(err)
	}
	stored := readBudget(t, db)
	if stored.MonthlyCallsUsed != 1 || stored.MonthlyInputTokensUsed != 20 || stored.DailyCallsUsed != 1 {
		t.Errorf("stored = monthly %d calls / %d input, daily %d calls; want 1 / 20, 1", stored.MonthlyCallsUsed, stored.MonthlyInputTokensUsed, stored.DailyCallsUsed)
	}
	if got.MonthlyCallsUsed != 1 || got.DailyCallsUsed != 1 {
		t.Errorf("returned monthly %d / daily %d calls, want 1 / 1", got.MonthlyCallsUsed, got.DailyCallsUsed)
	}
}

// 对照：单次读取跨日照常清零，记下的重置时间是这次的时刻；同一天再读不清
func TestCurrent_SingleReadRolloverOnSQLite(t *testing.T) {
	now := time.Date(2026, 11, 19, 3, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	db := openBudgetDB(t)
	seedYesterday(t, db, now)
	ctx := context.Background()
	ledger := &Ledger{repo: db.AIRoleBudget, now: clock}

	got, err := ledger.Current(ctx, ledgerRole)
	if err != nil {
		t.Fatal(err)
	}
	if got.DailyCallsUsed != 0 || got.DailyInputTokensUsed != 0 || got.MonthlyCallsUsed != 7 || !HasRemaining(got) {
		t.Fatalf("after rollover: %+v", got)
	}
	stored := readBudget(t, db)
	if stored.DailyCallsUsed != 0 || stored.DailyInputTokensUsed != 0 || stored.MonthlyCallsUsed != 7 {
		t.Fatalf("stored after rollover: %+v", stored)
	}

	if err := db.AIRoleBudget.IncrementUsage(ctx, ledgerRole, database.AIBudgetUsage{InputTokens: 20}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Hour)
	got, err = ledger.Current(ctx, ledgerRole)
	if err != nil {
		t.Fatal(err)
	}
	if got.DailyCallsUsed != 1 || got.DailyInputTokensUsed != 20 || HasRemaining(got) {
		t.Fatalf("same day second read: %+v", got)
	}
}
