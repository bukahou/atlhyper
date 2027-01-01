package portable

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type AIAutonomyDialect struct{}

func (d *AIAutonomyDialect) Select() (string, []any) {
	return `SELECT propose_plans, auto_execute, allowlist, updated_at, updated_by FROM ai_autonomy WHERE id = 1`, nil
}

func (d *AIAutonomyDialect) SetTriggerMode(role, mode string, at time.Time) (string, []any) {
	return `UPDATE ai_role_budget SET auto_trigger_mode = ?, updated_at = ? WHERE role = ?`, []any{mode, UTCStamp(at), role}
}

func (d *AIAutonomyDialect) ScanRow(row interface{ Scan(...any) error }) (*database.AIAutonomy, error) {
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
