package sqlite

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

type probeOpenedDialect struct{}

func (d *Dialect) ProbeOpened() database.ProbeOpenedDialect { return &probeOpenedDialect{} }

func (d *probeOpenedDialect) SelectByCluster(clusterID string) (string, []any) {
	return `SELECT host, opened_at FROM probe_first_opened WHERE cluster_id = ?`, []any{clusterID}
}

// Upsert 时刻存成 UTC 的 RFC 3339，按字面比就是按时间比
func (d *probeOpenedDialect) Upsert(clusterID, host string, openedAt time.Time) (string, []any) {
	return `INSERT INTO probe_first_opened (cluster_id, host, opened_at) VALUES (?, ?, ?)
		ON CONFLICT(cluster_id, host) DO UPDATE SET opened_at = min(opened_at, excluded.opened_at)`,
		[]any{clusterID, host, utcStamp(openedAt)}
}

func (d *probeOpenedDialect) ScanRow(row interface{ Scan(...any) error }) (string, time.Time, error) {
	var host, at string
	if err := row.Scan(&host, &at); err != nil {
		return "", time.Time{}, err
	}
	openedAt, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("probe_first_opened 的 opened_at %q: %w", at, err)
	}
	return host, openedAt, nil
}

var _ database.ProbeOpenedDialect = (*probeOpenedDialect)(nil)
