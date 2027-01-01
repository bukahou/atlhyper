package sqlite

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type probeTargetDialect struct{}

func (d *Dialect) ProbeTarget() database.ProbeTargetDialect { return &probeTargetDialect{} }

func (d *probeTargetDialect) SelectByCluster(clusterID string) (string, []any) {
	return `SELECT cluster_id, host, path, expect, interval_s, fail_after, updated_by, updated_at
		FROM probe_targets WHERE cluster_id = ? ORDER BY host`, []any{clusterID}
}

func (d *probeTargetDialect) Upsert(t *database.ProbeTarget) (string, []any) {
	return `INSERT INTO probe_targets (cluster_id, host, path, expect, interval_s, fail_after, updated_by, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(cluster_id, host) DO UPDATE SET path = excluded.path, expect = excluded.expect,
		interval_s = excluded.interval_s, fail_after = excluded.fail_after,
		updated_by = excluded.updated_by, updated_at = excluded.updated_at`,
		[]any{t.ClusterID, t.Host, t.Path, t.Expect, t.IntervalSeconds, t.FailAfter, t.UpdatedBy, portable.UTCStamp(t.UpdatedAt)}
}

func (d *probeTargetDialect) ScanRow(row interface{ Scan(...any) error }) (*database.ProbeTarget, error) {
	t := &database.ProbeTarget{}
	var at string
	if err := row.Scan(&t.ClusterID, &t.Host, &t.Path, &t.Expect, &t.IntervalSeconds, &t.FailAfter, &t.UpdatedBy, &at); err != nil {
		return nil, err
	}
	parsed, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return nil, fmt.Errorf("probe_targets 的 updated_at %q: %w", at, err)
	}
	t.UpdatedAt = parsed
	return t, nil
}

var _ database.ProbeTargetDialect = (*probeTargetDialect)(nil)
