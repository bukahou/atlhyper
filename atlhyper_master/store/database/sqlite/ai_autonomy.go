package sqlite

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type aiAutonomyDialect struct{}

func (d *aiAutonomyDialect) Select() (string, []any) {
	return `SELECT propose_plans, auto_execute, allowlist, updated_at, updated_by FROM ai_autonomy WHERE id = 1`, nil
}

func (d *aiAutonomyDialect) Upsert(a *database.AIAutonomy) (string, []any) {
	return `INSERT INTO ai_autonomy (id, propose_plans, auto_execute, allowlist, updated_at, updated_by) VALUES (1, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET propose_plans = excluded.propose_plans, auto_execute = excluded.auto_execute,
		allowlist = excluded.allowlist, updated_at = excluded.updated_at, updated_by = excluded.updated_by`,
		[]any{portable.BoolToInt(a.ProposePlans), portable.BoolToInt(a.AutoExecute), a.AllowlistJSON, portable.UTCStamp(a.UpdatedAt), a.UpdatedBy}
}

func (d *aiAutonomyDialect) SetTriggerMode(role, mode string, at time.Time) (string, []any) {
	return `UPDATE ai_role_budget SET auto_trigger_mode = ?, updated_at = ? WHERE role = ?`, []any{mode, portable.UTCStamp(at), role}
}

func (d *aiAutonomyDialect) ScanRow(row interface{ Scan(...any) error }) (*database.AIAutonomy, error) {
	a := &database.AIAutonomy{}
	var plans, auto int
	var at string
	if err := row.Scan(&plans, &auto, &a.AllowlistJSON, &at, &a.UpdatedBy); err != nil {
		return nil, err
	}
	a.ProposePlans, a.AutoExecute = plans != 0, auto != 0
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return nil, fmt.Errorf("ai_autonomy 的 updated_at %q: %w", at, err)
	}
	a.UpdatedAt = t
	return a, nil
}

var _ database.AIAutonomyDialect = (*aiAutonomyDialect)(nil)
