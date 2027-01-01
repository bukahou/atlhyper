package sqlite

import (
	"database/sql"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type newUsualDialect struct{}

func (d *Dialect) NewUsual() database.NewUsualDialect { return &newUsualDialect{} }

const newUsualCols = `cluster_id, service_key, entity_key, metric, incident_id, numbers, accepted_ms_p99, accepted_by, accepted_at, ended_at, end_reason, ended_by`

func (d *newUsualDialect) Insert(n *database.NewUsual) (string, []any) {
	return `INSERT INTO new_usuals (cluster_id, service_key, entity_key, metric, incident_id, numbers, accepted_ms_p99, accepted_by, accepted_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		[]any{n.ClusterID, n.ServiceKey, n.EntityKey, n.Metric, n.IncidentID, n.Numbers, n.P99Ms, n.AcceptedBy, portable.UTCStamp(n.AcceptedAt)}
}

func (d *newUsualDialect) End(id int64, at time.Time, reason, by string) (string, []any) {
	return `UPDATE new_usuals SET ended_at = ?, end_reason = ?, ended_by = ? WHERE id = ? AND end_reason = ''`,
		[]any{portable.UTCStamp(at), reason, by, id}
}

func (d *newUsualDialect) SelectByIncident(incidentID string) (string, []any) {
	return `SELECT id, ` + newUsualCols + ` FROM new_usuals WHERE incident_id = ? ORDER BY id`, []any{incidentID}
}

func (d *newUsualDialect) SelectSince(since time.Time) (string, []any) {
	return `SELECT id, ` + newUsualCols + ` FROM new_usuals WHERE end_reason = '' OR ended_at >= ? ORDER BY id`, []any{portable.UTCStamp(since)}
}

func (d *newUsualDialect) ScanRow(row interface{ Scan(...any) error }) (*database.NewUsual, error) {
	n := &database.NewUsual{}
	var acceptedAt string
	var endedAt sql.NullString
	if err := row.Scan(&n.ID, &n.ClusterID, &n.ServiceKey, &n.EntityKey, &n.Metric, &n.IncidentID, &n.Numbers, &n.P99Ms, &n.AcceptedBy, &acceptedAt,
		&endedAt, &n.EndReason, &n.EndedBy); err != nil {
		return nil, err
	}
	var err error
	if n.AcceptedAt, err = time.Parse(time.RFC3339, acceptedAt); err != nil {
		return nil, fmt.Errorf("新的平时 %d 的 accepted_at %q: %w", n.ID, acceptedAt, err)
	}
	if endedAt.Valid {
		at, err := time.Parse(time.RFC3339, endedAt.String)
		if err != nil {
			return nil, fmt.Errorf("新的平时 %d 的 ended_at %q: %w", n.ID, endedAt.String, err)
		}
		n.EndedAt = &at
	}
	return n, nil
}

var _ database.NewUsualDialect = (*newUsualDialect)(nil)
