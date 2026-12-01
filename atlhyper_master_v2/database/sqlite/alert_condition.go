package sqlite

import (
	"database/sql"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

type alertConditionDialect struct{}

const alertConditionColumns = `id, cluster_id, name, source, target_json, metric, op, threshold, unit, for_seconds, severity, enabled, created_by, created_at, updated_at`

func (d *alertConditionDialect) SelectAll(clusterID string) (string, []any) {
	if clusterID == "" {
		return `SELECT ` + alertConditionColumns + ` FROM alert_conditions ORDER BY created_at, id`, nil
	}
	return `SELECT ` + alertConditionColumns + ` FROM alert_conditions WHERE cluster_id = ? ORDER BY created_at, id`, []any{clusterID}
}

func (d *alertConditionDialect) SelectByID(id string) (string, []any) {
	return `SELECT ` + alertConditionColumns + ` FROM alert_conditions WHERE id = ?`, []any{id}
}

func (d *alertConditionDialect) Count(clusterID string) (string, []any) {
	return `SELECT COUNT(*) FROM alert_conditions WHERE cluster_id = ?`, []any{clusterID}
}

func (d *alertConditionDialect) Insert(c *database.AlertCondition) (string, []any) {
	return `INSERT INTO alert_conditions (` + alertConditionColumns + `) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		[]any{c.ID, c.ClusterID, c.Name, c.Source, c.TargetJSON, c.Metric, c.Op, c.Threshold, c.Unit, c.ForSeconds, c.Severity,
			boolToInt(c.Enabled), c.CreatedBy, utcStamp(c.CreatedAt), utcStamp(c.UpdatedAt)}
}

func (d *alertConditionDialect) Update(c *database.AlertCondition) (string, []any) {
	return `UPDATE alert_conditions SET cluster_id = ?, name = ?, source = ?, target_json = ?, metric = ?, op = ?, threshold = ?, unit = ?,
		for_seconds = ?, severity = ?, enabled = ?, updated_at = ? WHERE id = ?`,
		[]any{c.ClusterID, c.Name, c.Source, c.TargetJSON, c.Metric, c.Op, c.Threshold, c.Unit, c.ForSeconds, c.Severity,
			boolToInt(c.Enabled), utcStamp(c.UpdatedAt), c.ID}
}

func (d *alertConditionDialect) Delete(id string) (string, []any) {
	return `DELETE FROM alert_conditions WHERE id = ?`, []any{id}
}

func (d *alertConditionDialect) ScanRow(rows *sql.Rows) (*database.AlertCondition, error) {
	c := &database.AlertCondition{}
	var enabled int
	var created, updated string
	if err := rows.Scan(&c.ID, &c.ClusterID, &c.Name, &c.Source, &c.TargetJSON, &c.Metric, &c.Op, &c.Threshold, &c.Unit,
		&c.ForSeconds, &c.Severity, &enabled, &c.CreatedBy, &created, &updated); err != nil {
		return nil, err
	}
	c.Enabled = enabled != 0
	var err error
	if c.CreatedAt, err = time.Parse(time.RFC3339, created); err != nil {
		return nil, fmt.Errorf("alert_conditions.created_at %q: %w", created, err)
	}
	if c.UpdatedAt, err = time.Parse(time.RFC3339, updated); err != nil {
		return nil, fmt.Errorf("alert_conditions.updated_at %q: %w", updated, err)
	}
	return c, nil
}

var _ database.AlertConditionDialect = (*alertConditionDialect)(nil)
