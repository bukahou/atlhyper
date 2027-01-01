package sqlite

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type probeOutsideDialect struct{ portable.ProbeOutsideDialect }

func (d *Dialect) ProbeOutside() database.ProbeOutsideDialect { return &probeOutsideDialect{} }

func (d *probeOutsideDialect) Upsert(row *database.ProbeOutside) (string, []any) {
	return `INSERT INTO probe_outside_confirmed (cluster_id, host, confirmed_by, confirmed_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(cluster_id, host) DO UPDATE SET confirmed_by = excluded.confirmed_by, confirmed_at = excluded.confirmed_at`,
		[]any{row.ClusterID, row.Host, row.ConfirmedBy, portable.UTCStamp(row.ConfirmedAt)}
}

var _ database.ProbeOutsideDialect = (*probeOutsideDialect)(nil)
