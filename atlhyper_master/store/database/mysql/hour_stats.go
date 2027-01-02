package mysql

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type hourStatsDialect struct{ portable.HourStatsDialect }

func (d *Dialect) HourStats() database.HourStatsDialect { return &hourStatsDialect{} }

func (d *hourStatsDialect) Save(r *database.HourStatsRow) (string, []any) {
	payload := r.Payload
	if payload == nil {
		payload = []byte{}
	}
	return `INSERT INTO hour_stats (` + portable.HourStatsKeyColumns + `, payload, computed_at) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE
			scheme = VALUES(scheme), source_rows = VALUES(source_rows), payload = VALUES(payload), computed_at = VALUES(computed_at)`,
		[]any{r.ClusterID, r.Part, portable.UTCStamp(r.Hour), r.Scheme, r.SourceRows, payload, portable.UTCStamp(r.ComputedAt)}
}

var _ database.HourStatsDialect = (*hourStatsDialect)(nil)
