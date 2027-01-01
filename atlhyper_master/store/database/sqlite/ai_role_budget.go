// AIRoleBudget SQLite Dialect 实现
package sqlite

import (
	"database/sql"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type aiRoleBudgetDialect struct{ portable.AIRoleBudgetDialect }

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
		dailyResetAt = sql.NullString{String: portable.UTCStamp(*b.DailyResetAt), Valid: true}
	}
	if b.MonthlyResetAt != nil {
		monthlyResetAt = sql.NullString{String: portable.UTCStamp(*b.MonthlyResetAt), Valid: true}
	}
	args := []any{
		b.Role,
		b.DailyInputTokenLimit, b.DailyOutputTokenLimit, b.DailyCallLimit,
		b.DailyInputTokensUsed, b.DailyOutputTokensUsed, b.DailyCallsUsed, b.DailyCacheReadTokensUsed, dailyResetAt,
		b.MonthlyInputTokenLimit, b.MonthlyOutputTokenLimit, b.MonthlyCallLimit,
		b.MonthlyInputTokensUsed, b.MonthlyOutputTokensUsed, b.MonthlyCallsUsed, b.MonthlyCacheReadTokensUsed, monthlyResetAt,
		b.FallbackProviderID, b.AutoTriggerMinSeverity,
		b.AutoTriggerMode, b.ScheduleStartTime, b.ScheduleEndTime,
		portable.UTCStamp(b.UpdatedAt),
	}
	return query, args
}

var _ database.AIRoleBudgetDialect = (*aiRoleBudgetDialect)(nil)
