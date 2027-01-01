package portable

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type ProbeOutsideDialect struct{}

func (d *ProbeOutsideDialect) SelectByCluster(clusterID string) (string, []any) {
	return `SELECT cluster_id, host, confirmed_by, confirmed_at FROM probe_outside_confirmed WHERE cluster_id = ?`, []any{clusterID}
}

func (d *ProbeOutsideDialect) Delete(clusterID, host string) (string, []any) {
	return `DELETE FROM probe_outside_confirmed WHERE cluster_id = ? AND host = ?`, []any{clusterID, host}
}

func (d *ProbeOutsideDialect) ScanRow(row interface{ Scan(...any) error }) (*database.ProbeOutside, error) {
	out, at := &database.ProbeOutside{}, ""
	if err := row.Scan(&out.ClusterID, &out.Host, &out.ConfirmedBy, &at); err != nil {
		return nil, err
	}
	var err error
	if out.ConfirmedAt, err = time.Parse(time.RFC3339, at); err != nil {
		return nil, fmt.Errorf("probe_outside_confirmed 的 confirmed_at %q: %w", at, err)
	}
	return out, nil
}
