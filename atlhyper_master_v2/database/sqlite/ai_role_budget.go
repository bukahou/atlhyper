// atlhyper_master_v2/database/sqlite/ai_role_budget.go
// AIRoleBudget SQLite Dialect 实现
package sqlite

import (
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

type aiRoleBudgetDialect struct{}

func (d *aiRoleBudgetDialect) Upsert(b *database.AIRoleBudget) (string, []any) {
	query := `INSERT OR REPLACE INTO ai_role_budget
		(role,
		 daily_input_token_limit, daily_output_token_limit, daily_call_limit,
		 daily_input_tokens_used, daily_output_tokens_used, daily_calls_used, daily_cache_read_tokens_used, daily_reset_at,
		 monthly_input_token_limit, monthly_output_token_limit, monthly_call_limit,
		 monthly_input_tokens_used, monthly_output_tokens_used, monthly_calls_used, monthly_cache_read_tokens_used, monthly_reset_at,
		 fallback_provider_id, auto_trigger_min_severity,
		 auto_trigger_mode, schedule_start_time, schedule_end_time,
		 updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	var dailyResetAt, monthlyResetAt sql.NullString
	if b.DailyResetAt != nil {
		dailyResetAt = sql.NullString{String: utcStamp(*b.DailyResetAt), Valid: true}
	}
	if b.MonthlyResetAt != nil {
		monthlyResetAt = sql.NullString{String: utcStamp(*b.MonthlyResetAt), Valid: true}
	}
	args := []any{
		b.Role,
		b.DailyInputTokenLimit, b.DailyOutputTokenLimit, b.DailyCallLimit,
		b.DailyInputTokensUsed, b.DailyOutputTokensUsed, b.DailyCallsUsed, b.DailyCacheReadTokensUsed, dailyResetAt,
		b.MonthlyInputTokenLimit, b.MonthlyOutputTokenLimit, b.MonthlyCallLimit,
		b.MonthlyInputTokensUsed, b.MonthlyOutputTokensUsed, b.MonthlyCallsUsed, b.MonthlyCacheReadTokensUsed, monthlyResetAt,
		b.FallbackProviderID, b.AutoTriggerMinSeverity,
		b.AutoTriggerMode, b.ScheduleStartTime, b.ScheduleEndTime,
		utcStamp(b.UpdatedAt),
	}
	return query, args
}

const selectBudgetCols = `role,
	daily_input_token_limit, daily_output_token_limit, daily_call_limit,
	daily_input_tokens_used, daily_output_tokens_used, daily_calls_used, daily_cache_read_tokens_used, daily_reset_at,
	monthly_input_token_limit, monthly_output_token_limit, monthly_call_limit,
	monthly_input_tokens_used, monthly_output_tokens_used, monthly_calls_used, monthly_cache_read_tokens_used, monthly_reset_at,
	fallback_provider_id, auto_trigger_min_severity,
	auto_trigger_mode, schedule_start_time, schedule_end_time,
	updated_at`

func (d *aiRoleBudgetDialect) SelectByRole(role string) (string, []any) {
	return `SELECT ` + selectBudgetCols + ` FROM ai_role_budget WHERE role = ?`, []any{role}
}

func (d *aiRoleBudgetDialect) SelectAll() (string, []any) {
	return `SELECT ` + selectBudgetCols + ` FROM ai_role_budget ORDER BY role`, nil
}

func (d *aiRoleBudgetDialect) Delete(role string) (string, []any) {
	return `DELETE FROM ai_role_budget WHERE role = ?`, []any{role}
}

func (d *aiRoleBudgetDialect) IncrementUsage(role string, u database.AIBudgetUsage) (string, []any) {
	now := utcStamp(time.Now())
	return `UPDATE ai_role_budget SET
		daily_input_tokens_used = daily_input_tokens_used + ?,
		daily_output_tokens_used = daily_output_tokens_used + ?,
		daily_calls_used = daily_calls_used + 1,
		daily_cache_read_tokens_used = daily_cache_read_tokens_used + ?,
		monthly_input_tokens_used = monthly_input_tokens_used + ?,
		monthly_output_tokens_used = monthly_output_tokens_used + ?,
		monthly_calls_used = monthly_calls_used + 1,
		monthly_cache_read_tokens_used = monthly_cache_read_tokens_used + ?,
		updated_at = ?
		WHERE role = ?`,
		[]any{u.InputTokens, u.OutputTokens, u.CacheReadTokens, u.InputTokens, u.OutputTokens, u.CacheReadTokens, now, role}
}

// ResetDailyUsage 上次日重置早于 periodStart 才清零：两次读取交错时，后到的那次不抹掉本期已经记下的用量
// （重置时间按 database.Stamp 存，同一格式的字符串比较即时间先后）
func (d *aiRoleBudgetDialect) ResetDailyUsage(role string, periodStart, now time.Time) (string, []any) {
	stamp := utcStamp(now)
	return `UPDATE ai_role_budget SET
		daily_input_tokens_used = 0, daily_output_tokens_used = 0, daily_calls_used = 0, daily_cache_read_tokens_used = 0,
		daily_reset_at = ?, updated_at = ?
		WHERE role = ? AND (daily_reset_at IS NULL OR daily_reset_at < ?)`,
		[]any{stamp, stamp, role, utcStamp(periodStart)}
}

// ResetMonthlyUsage 上次月重置早于 periodStart 才清零（同 ResetDailyUsage）
func (d *aiRoleBudgetDialect) ResetMonthlyUsage(role string, periodStart, now time.Time) (string, []any) {
	stamp := utcStamp(now)
	return `UPDATE ai_role_budget SET
		monthly_input_tokens_used = 0, monthly_output_tokens_used = 0, monthly_calls_used = 0, monthly_cache_read_tokens_used = 0,
		monthly_reset_at = ?, updated_at = ?
		WHERE role = ? AND (monthly_reset_at IS NULL OR monthly_reset_at < ?)`,
		[]any{stamp, stamp, role, utcStamp(periodStart)}
}

func (d *aiRoleBudgetDialect) ScanRow(rows *sql.Rows) (*database.AIRoleBudget, error) {
	b := &database.AIRoleBudget{}
	var fallbackID sql.NullInt64
	var dailyResetAt, monthlyResetAt, updatedAt sql.NullString
	var autoTrigger, autoMode, schedStart, schedEnd sql.NullString

	err := rows.Scan(
		&b.Role,
		&b.DailyInputTokenLimit, &b.DailyOutputTokenLimit, &b.DailyCallLimit,
		&b.DailyInputTokensUsed, &b.DailyOutputTokensUsed, &b.DailyCallsUsed, &b.DailyCacheReadTokensUsed, &dailyResetAt,
		&b.MonthlyInputTokenLimit, &b.MonthlyOutputTokenLimit, &b.MonthlyCallLimit,
		&b.MonthlyInputTokensUsed, &b.MonthlyOutputTokensUsed, &b.MonthlyCallsUsed, &b.MonthlyCacheReadTokensUsed, &monthlyResetAt,
		&fallbackID, &autoTrigger,
		&autoMode, &schedStart, &schedEnd,
		&updatedAt,
	)
	if err != nil {
		return nil, err
	}

	if fallbackID.Valid {
		b.FallbackProviderID = &fallbackID.Int64
	}
	if autoTrigger.Valid {
		b.AutoTriggerMinSeverity = autoTrigger.String
	} else {
		b.AutoTriggerMinSeverity = "critical"
	}
	if autoMode.Valid && autoMode.String != "" {
		b.AutoTriggerMode = autoMode.String
	} else {
		b.AutoTriggerMode = "auto"
	}
	b.ScheduleStartTime = schedStart.String
	b.ScheduleEndTime = schedEnd.String
	if dailyResetAt.Valid {
		t, _ := time.Parse(time.RFC3339, dailyResetAt.String)
		b.DailyResetAt = &t
	}
	if monthlyResetAt.Valid {
		t, _ := time.Parse(time.RFC3339, monthlyResetAt.String)
		b.MonthlyResetAt = &t
	}
	if updatedAt.Valid {
		b.UpdatedAt, _ = time.Parse(time.RFC3339, updatedAt.String)
	}

	return b, nil
}

var _ database.AIRoleBudgetDialect = (*aiRoleBudgetDialect)(nil)
