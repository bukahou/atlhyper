package mysql

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type aiAutonomyDialect struct{ portable.AIAutonomyDialect }

func (d *aiAutonomyDialect) Upsert(a *database.AIAutonomy) (string, []any) {
	return `INSERT INTO ai_autonomy (id, propose_plans, auto_execute, allowlist, updated_at, updated_by) VALUES (1, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE propose_plans = VALUES(propose_plans), auto_execute = VALUES(auto_execute),
		allowlist = VALUES(allowlist), updated_at = VALUES(updated_at), updated_by = VALUES(updated_by)`,
		[]any{portable.BoolToInt(a.ProposePlans), portable.BoolToInt(a.AutoExecute), a.AllowlistJSON, portable.UTCStamp(a.UpdatedAt), a.UpdatedBy}
}

var _ database.AIAutonomyDialect = (*aiAutonomyDialect)(nil)
