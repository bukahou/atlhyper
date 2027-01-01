package sqlite

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type aiAutonomyDialect struct{ portable.AIAutonomyDialect }

func (d *aiAutonomyDialect) Upsert(a *database.AIAutonomy) (string, []any) {
	return `INSERT INTO ai_autonomy (id, propose_plans, auto_execute, allowlist, updated_at, updated_by) VALUES (1, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET propose_plans = excluded.propose_plans, auto_execute = excluded.auto_execute,
		allowlist = excluded.allowlist, updated_at = excluded.updated_at, updated_by = excluded.updated_by`,
		[]any{portable.BoolToInt(a.ProposePlans), portable.BoolToInt(a.AutoExecute), a.AllowlistJSON, portable.UTCStamp(a.UpdatedAt), a.UpdatedBy}
}

var _ database.AIAutonomyDialect = (*aiAutonomyDialect)(nil)
