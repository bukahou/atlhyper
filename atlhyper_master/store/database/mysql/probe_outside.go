package mysql

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type probeOutsideDialect struct{ portable.ProbeOutsideDialect }

func (d *Dialect) ProbeOutside() database.ProbeOutsideDialect { return &probeOutsideDialect{} }

func (d *probeOutsideDialect) Upsert(row *database.ProbeOutside) (string, []any) {
	return `INSERT INTO probe_outside_confirmed (cluster_id, host, confirmed_by, confirmed_at) VALUES (?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE confirmed_by = VALUES(confirmed_by), confirmed_at = VALUES(confirmed_at)`,
		[]any{row.ClusterID, row.Host, row.ConfirmedBy, portable.UTCStamp(row.ConfirmedAt)}
}

var _ database.ProbeOutsideDialect = (*probeOutsideDialect)(nil)
