package sqlite

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

type tracedServiceWorkloadDialect struct{}

func (d *Dialect) TracedServiceWorkload() database.TracedServiceWorkloadDialect {
	return &tracedServiceWorkloadDialect{}
}

const tracedServiceWorkloadCols = `cluster_id, namespace, service, deployment, last_seen, confirmed_at`

func (d *tracedServiceWorkloadDialect) SelectAll() (string, []any) {
	return `SELECT ` + tracedServiceWorkloadCols + ` FROM traced_service_workloads`, nil
}

func (d *tracedServiceWorkloadDialect) Upsert(w database.TracedServiceWorkload) (string, []any) {
	return `INSERT INTO traced_service_workloads (` + tracedServiceWorkloadCols + `) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(cluster_id, namespace, service) DO UPDATE SET
			deployment = excluded.deployment,
			last_seen = excluded.last_seen,
			confirmed_at = excluded.confirmed_at`,
		[]any{w.ClusterID, w.Namespace, w.Service, w.Deployment, utcStamp(w.LastSeen), utcStamp(w.ConfirmedAt)}
}

func (d *tracedServiceWorkloadDialect) Delete(k database.TracedServiceWorkloadKey) (string, []any) {
	return `DELETE FROM traced_service_workloads WHERE cluster_id = ? AND namespace = ? AND service = ?`,
		[]any{k.ClusterID, k.Namespace, k.Service}
}

func (d *tracedServiceWorkloadDialect) DeleteConfirmedBefore(before time.Time) (string, []any) {
	return `DELETE FROM traced_service_workloads WHERE confirmed_at < ?`, []any{utcStamp(before)}
}

func (d *tracedServiceWorkloadDialect) ScanRow(row interface{ Scan(...any) error }) (database.TracedServiceWorkload, error) {
	var w database.TracedServiceWorkload
	var lastSeen, confirmedAt string
	if err := row.Scan(&w.ClusterID, &w.Namespace, &w.Service, &w.Deployment, &lastSeen, &confirmedAt); err != nil {
		return w, err
	}
	var err error
	if w.LastSeen, err = time.Parse(time.RFC3339, lastSeen); err != nil {
		return w, fmt.Errorf("服务名对应的 last_seen %q: %w", lastSeen, err)
	}
	if w.ConfirmedAt, err = time.Parse(time.RFC3339, confirmedAt); err != nil {
		return w, fmt.Errorf("服务名对应的 confirmed_at %q: %w", confirmedAt, err)
	}
	return w, nil
}

var _ database.TracedServiceWorkloadDialect = (*tracedServiceWorkloadDialect)(nil)
