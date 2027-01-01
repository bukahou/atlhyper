package sqlite

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type probeTargetDialect struct{ portable.ProbeTargetDialect }

func (d *Dialect) ProbeTarget() database.ProbeTargetDialect { return &probeTargetDialect{} }

func (d *probeTargetDialect) Upsert(t *database.ProbeTarget) (string, []any) {
	return `INSERT INTO probe_targets (cluster_id, host, path, expect, interval_s, fail_after, updated_by, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(cluster_id, host) DO UPDATE SET path = excluded.path, expect = excluded.expect,
		interval_s = excluded.interval_s, fail_after = excluded.fail_after,
		updated_by = excluded.updated_by, updated_at = excluded.updated_at`,
		[]any{t.ClusterID, t.Host, t.Path, t.Expect, t.IntervalSeconds, t.FailAfter, t.UpdatedBy, portable.UTCStamp(t.UpdatedAt)}
}

var _ database.ProbeTargetDialect = (*probeTargetDialect)(nil)
