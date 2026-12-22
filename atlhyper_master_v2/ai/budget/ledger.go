// Package budget AI 角色预算：「取预算 → 跨日 / 跨月清零 → 判断余额」只有这一处。
// 对话、深度分析、后台自动分析都经它判断，不各写一份。
package budget

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/common/logger"
)

var log = logger.Module("AI-Budget")

// Ledger 角色预算账本
type Ledger struct {
	repo database.AIRoleBudgetRepository
	now  func() time.Time
}

// NewLedger 创建账本
func NewLedger(repo database.AIRoleBudgetRepository) *Ledger {
	return &Ledger{repo: repo, now: time.Now}
}

// Current 取角色当前周期的预算：跨了自然日 / 自然月（按 UTC）的先把用量清零。
// 从没重置过的（种子数据、新建的预算）视为已到期。没有预算记录返回 (nil, nil)，表示不限额。
// 清零带周期条件：读到上一期之后、清零之前已经有别的读取清过并记了本期用量时，这次清零不生效，改为重读库里本期的用量
func (l *Ledger) Current(ctx context.Context, role string) (*database.AIRoleBudget, error) {
	b, err := l.repo.Get(ctx, role)
	if err != nil {
		return nil, fmt.Errorf("读取角色 %s 的预算: %w", role, err)
	}
	if b == nil {
		return nil, nil
	}
	now := l.now().UTC()
	stale := false // 有一项清零没生效：手上这份是上一期的，要重读
	if dailyRolloverDue(b.DailyResetAt, now) {
		reset, err := l.repo.ResetDailyUsage(ctx, role, dayStart(now), now)
		if err != nil {
			return nil, fmt.Errorf("重置角色 %s 的日用量: %w", role, err)
		}
		if reset {
			b.DailyInputTokensUsed, b.DailyOutputTokensUsed, b.DailyCallsUsed, b.DailyCacheReadTokensUsed = 0, 0, 0, 0
			log.Info("角色预算跨日清零", "role", role)
		} else {
			stale = true
		}
	}
	if monthlyRolloverDue(b.MonthlyResetAt, now) {
		reset, err := l.repo.ResetMonthlyUsage(ctx, role, monthStart(now), now)
		if err != nil {
			return nil, fmt.Errorf("重置角色 %s 的月用量: %w", role, err)
		}
		if reset {
			b.MonthlyInputTokensUsed, b.MonthlyOutputTokensUsed, b.MonthlyCallsUsed, b.MonthlyCacheReadTokensUsed = 0, 0, 0, 0
			log.Info("角色预算跨月清零", "role", role)
		} else {
			stale = true
		}
	}
	if stale {
		if b, err = l.repo.Get(ctx, role); err != nil {
			return nil, fmt.Errorf("重读角色 %s 的预算: %w", role, err)
		}
	}
	return b, nil
}

// HasRemaining 当前周期是否还有余额（各项限额为 0 表示不限）；nil = 不限额
func HasRemaining(b *database.AIRoleBudget) bool {
	if b == nil {
		return true
	}
	limits := []struct{ limit, used int }{
		{b.DailyInputTokenLimit, b.DailyInputTokensUsed},
		{b.DailyOutputTokenLimit, b.DailyOutputTokensUsed},
		{b.DailyCallLimit, b.DailyCallsUsed},
		{b.MonthlyInputTokenLimit, b.MonthlyInputTokensUsed},
		{b.MonthlyOutputTokenLimit, b.MonthlyOutputTokensUsed},
		{b.MonthlyCallLimit, b.MonthlyCallsUsed},
	}
	for _, l := range limits {
		if l.limit > 0 && l.used >= l.limit {
			return false
		}
	}
	return true
}

// dayStart / monthStart 周期的起点：UTC 自然日 / 自然月的 0 点。上次重置早于起点即到期，库里的清零用同一个起点
func dayStart(now time.Time) time.Time {
	y, m, d := now.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func monthStart(now time.Time) time.Time {
	y, m, _ := now.UTC().Date()
	return time.Date(y, m, 1, 0, 0, 0, 0, time.UTC)
}

func dailyRolloverDue(resetAt *time.Time, now time.Time) bool {
	return resetAt == nil || resetAt.Before(dayStart(now))
}

func monthlyRolloverDue(resetAt *time.Time, now time.Time) bool {
	return resetAt == nil || resetAt.Before(monthStart(now))
}

// 用完的是哪个周期的额度
const (
	PeriodDaily   = "daily"   // 每天的额度：UTC 次日 0 点恢复
	PeriodMonthly = "monthly" // 每月的额度：UTC 下月 1 日 0 点恢复
)

// 用完的是哪一项
const (
	LimitCalls        = "calls"         // 调用次数
	LimitInputTokens  = "input_tokens"  // 输入 token
	LimitOutputTokens = "output_tokens" // 输出 token
)

// Exhaustion 额度用完了：哪个用途、哪个周期、哪一项、什么时候恢复
type Exhaustion struct {
	Role     string    `json:"role"`
	Period   string    `json:"period"`
	Limit    string    `json:"limit"`
	ResetsAt time.Time `json:"resetsAt"`
}

// ExhaustionOf 当前周期额度用完时说清是哪个周期、哪一项、什么时候恢复（与 HasRemaining 同一组限额）；还有余额或不限额为 nil。
// 日与月都用完时按月（恢复得晚）；同一周期几项都用完时按次数、输入 token、输出 token 的顺序取第一项
func ExhaustionOf(b *database.AIRoleBudget, now time.Time) *Exhaustion {
	if b == nil || HasRemaining(b) {
		return nil
	}
	now = now.UTC()
	y, m, d := now.Date()
	if limit := firstOver(b.MonthlyCallLimit, b.MonthlyCallsUsed, b.MonthlyInputTokenLimit, b.MonthlyInputTokensUsed, b.MonthlyOutputTokenLimit, b.MonthlyOutputTokensUsed); limit != "" {
		return &Exhaustion{Role: b.Role, Period: PeriodMonthly, Limit: limit, ResetsAt: time.Date(y, m+1, 1, 0, 0, 0, 0, time.UTC)}
	}
	limit := firstOver(b.DailyCallLimit, b.DailyCallsUsed, b.DailyInputTokenLimit, b.DailyInputTokensUsed, b.DailyOutputTokenLimit, b.DailyOutputTokensUsed)
	return &Exhaustion{Role: b.Role, Period: PeriodDaily, Limit: limit, ResetsAt: time.Date(y, m, d+1, 0, 0, 0, 0, time.UTC)}
}

// firstOver 一个周期里第一项用完的（次数、输入 token、输出 token）；都没用完为空串
func firstOver(callLimit, calls, inLimit, in, outLimit, out int) string {
	over := func(limit, used int) bool { return limit > 0 && used >= limit }
	switch {
	case over(callLimit, calls):
		return LimitCalls
	case over(inLimit, in):
		return LimitInputTokens
	case over(outLimit, out):
		return LimitOutputTokens
	}
	return ""
}
