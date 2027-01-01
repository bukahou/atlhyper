// EventDialect 里写法通用的语句
package portable

import (
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type EventDialect struct{}

func (d *EventDialect) ListByCluster(clusterID string, opts database.EventQueryOpts) (string, []any) {
	query := `
		SELECT id, dedup_key, cluster_id, namespace, name, type, reason, message,
			source_component, source_host,
			involved_kind, involved_name, involved_namespace,
			first_timestamp, last_timestamp, count, created_at, updated_at
		FROM cluster_events
		WHERE cluster_id = ?
	`
	args := []any{clusterID}

	if opts.Type != "" {
		query += " AND type = ?"
		args = append(args, opts.Type)
	}
	if !opts.Since.IsZero() {
		query += " AND last_timestamp >= ?"
		args = append(args, UTCStamp(opts.Since))
	}

	query += " ORDER BY last_timestamp DESC"

	if opts.Limit > 0 {
		query += " LIMIT ?"
		args = append(args, opts.Limit)
	}
	if opts.Offset > 0 {
		query += " OFFSET ?"
		args = append(args, opts.Offset)
	}

	return query, args
}

func (d *EventDialect) ListByInvolvedResource(clusterID, kind, namespace, name string) (string, []any) {
	query := `
		SELECT id, dedup_key, cluster_id, namespace, name, type, reason, message,
			source_component, source_host,
			involved_kind, involved_name, involved_namespace,
			first_timestamp, last_timestamp, count, created_at, updated_at
		FROM cluster_events
		WHERE cluster_id = ? AND involved_kind = ? AND involved_namespace = ? AND involved_name = ?
		ORDER BY last_timestamp DESC
	`
	return query, []any{clusterID, kind, namespace, name}
}

func (d *EventDialect) DeleteBefore(clusterID string, before time.Time) (string, []any) {
	return "DELETE FROM cluster_events WHERE cluster_id = ? AND last_timestamp < ?",
		[]any{clusterID, UTCStamp(before)}
}

func (d *EventDialect) CountByCluster(clusterID string) (string, []any) {
	return "SELECT COUNT(*) FROM cluster_events WHERE cluster_id = ?", []any{clusterID}
}

func (d *EventDialect) ScanRow(rows *sql.Rows) (*database.ClusterEvent, error) {
	var e database.ClusterEvent
	var firstTS, lastTS, createdAt, updatedAt string
	err := rows.Scan(
		&e.ID, &e.DedupKey, &e.ClusterID, &e.Namespace, &e.Name,
		&e.Type, &e.Reason, &e.Message,
		&e.SourceComponent, &e.SourceHost,
		&e.InvolvedKind, &e.InvolvedName, &e.InvolvedNamespace,
		&firstTS, &lastTS, &e.Count, &createdAt, &updatedAt,
	)
	if err != nil {
		return nil, err
	}
	e.FirstTimestamp, _ = time.Parse(time.RFC3339, firstTS)
	e.LastTimestamp, _ = time.Parse(time.RFC3339, lastTS)
	e.CreatedAt, _ = time.Parse(time.RFC3339, createdAt)
	e.UpdatedAt, _ = time.Parse(time.RFC3339, updatedAt)
	return &e, nil
}

func (d *EventDialect) ScanHourlyKindCount(rows *sql.Rows) (*database.HourlyKindCount, error) {
	var h database.HourlyKindCount
	if err := rows.Scan(&h.Hour, &h.Kind, &h.Count); err != nil {
		return nil, err
	}
	return &h, nil
}
