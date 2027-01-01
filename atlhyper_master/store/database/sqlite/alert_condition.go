package sqlite

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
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
			portable.BoolToInt(c.Enabled), c.CreatedBy, portable.UTCStamp(c.CreatedAt), portable.UTCStamp(c.UpdatedAt)}
}

func (d *alertConditionDialect) Update(c *database.AlertCondition) (string, []any) {
	return `UPDATE alert_conditions SET cluster_id = ?, name = ?, source = ?, target_json = ?, metric = ?, op = ?, threshold = ?, unit = ?,
		for_seconds = ?, severity = ?, enabled = ?, updated_at = ? WHERE id = ?`,
		[]any{c.ClusterID, c.Name, c.Source, c.TargetJSON, c.Metric, c.Op, c.Threshold, c.Unit, c.ForSeconds, c.Severity,
			portable.BoolToInt(c.Enabled), portable.UTCStamp(c.UpdatedAt), c.ID}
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

const alertConditionProgressColumns = `condition_id, cluster_id, phase, breach_since, clear_since, recovering_at, incident_id, recurrence, occurrences, subject, root_cause, severity, evaluated_at, detector_key, detector_target`

func (d *alertConditionDialect) SelectProgress() (string, []any) {
	return `SELECT ` + alertConditionProgressColumns + ` FROM alert_condition_progress ORDER BY condition_id`, nil
}

func (d *alertConditionDialect) DeleteAllProgress() (string, []any) {
	return `DELETE FROM alert_condition_progress`, nil
}

func (d *alertConditionDialect) InsertProgress(p *database.AlertConditionProgress) (string, []any, error) {
	stamps := make([]string, len(p.Occurrences))
	for i, at := range p.Occurrences {
		stamps[i] = portable.UTCStamp(at)
	}
	occurrences, err := json.Marshal(stamps)
	if err != nil {
		return "", nil, err
	}
	return `INSERT INTO alert_condition_progress (` + alertConditionProgressColumns + `) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		[]any{p.ConditionID, p.ClusterID, p.Phase, portable.NullableStamp(p.BreachSince), portable.NullableStamp(p.ClearSince), portable.NullableStamp(p.RecoveringAt),
			p.IncidentID, p.Recurrence, string(occurrences), p.Subject, p.RootCause, p.Severity, portable.UTCStamp(p.EvaluatedAt), p.DetectorKey, p.DetectorTarget}, nil
}

func (d *alertConditionDialect) ScanProgress(rows *sql.Rows) (*database.AlertConditionProgress, error) {
	p := &database.AlertConditionProgress{}
	var breach, clear, recovering sql.NullString
	var occurrences, evaluated string
	if err := rows.Scan(&p.ConditionID, &p.ClusterID, &p.Phase, &breach, &clear, &recovering, &p.IncidentID, &p.Recurrence,
		&occurrences, &p.Subject, &p.RootCause, &p.Severity, &evaluated, &p.DetectorKey, &p.DetectorTarget); err != nil {
		return nil, err
	}
	p.BreachSince, p.ClearSince, p.RecoveringAt = portable.ParseNullableStamp(breach), portable.ParseNullableStamp(clear), portable.ParseNullableStamp(recovering)
	var stamps []string
	if err := json.Unmarshal([]byte(occurrences), &stamps); err != nil {
		return nil, fmt.Errorf("alert_condition_progress.occurrences %q: %w", occurrences, err)
	}
	for _, s := range stamps {
		at, err := time.Parse(time.RFC3339, s)
		if err != nil {
			return nil, fmt.Errorf("alert_condition_progress.occurrences %q: %w", s, err)
		}
		p.Occurrences = append(p.Occurrences, at)
	}
	var err error
	if p.EvaluatedAt, err = time.Parse(time.RFC3339, evaluated); err != nil {
		return nil, fmt.Errorf("alert_condition_progress.evaluated_at %q: %w", evaluated, err)
	}
	return p, nil
}

var _ database.AlertConditionDialect = (*alertConditionDialect)(nil)
