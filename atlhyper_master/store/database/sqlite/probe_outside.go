package sqlite

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type probeOutsideDialect struct{}

func (d *Dialect) ProbeOutside() database.ProbeOutsideDialect { return &probeOutsideDialect{} }

func (d *probeOutsideDialect) SelectByCluster(clusterID string) (string, []any) {
	return `SELECT cluster_id, host, confirmed_by, confirmed_at FROM probe_outside_confirmed WHERE cluster_id = ?`, []any{clusterID}
}

func (d *probeOutsideDialect) Upsert(row *database.ProbeOutside) (string, []any) {
	return `INSERT INTO probe_outside_confirmed (cluster_id, host, confirmed_by, confirmed_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(cluster_id, host) DO UPDATE SET confirmed_by = excluded.confirmed_by, confirmed_at = excluded.confirmed_at`,
		[]any{row.ClusterID, row.Host, row.ConfirmedBy, portable.UTCStamp(row.ConfirmedAt)}
}

func (d *probeOutsideDialect) Delete(clusterID, host string) (string, []any) {
	return `DELETE FROM probe_outside_confirmed WHERE cluster_id = ? AND host = ?`, []any{clusterID, host}
}

func (d *probeOutsideDialect) ScanRow(row interface{ Scan(...any) error }) (*database.ProbeOutside, error) {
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

var _ database.ProbeOutsideDialect = (*probeOutsideDialect)(nil)
