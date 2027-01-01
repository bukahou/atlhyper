package portable

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type ProbeTargetDialect struct{}

func (d *ProbeTargetDialect) SelectByCluster(clusterID string) (string, []any) {
	return `SELECT cluster_id, host, path, expect, interval_s, fail_after, updated_by, updated_at
		FROM probe_targets WHERE cluster_id = ? ORDER BY host`, []any{clusterID}
}

func (d *ProbeTargetDialect) ScanRow(row interface{ Scan(...any) error }) (*database.ProbeTarget, error) {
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
