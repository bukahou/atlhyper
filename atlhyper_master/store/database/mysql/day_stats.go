package mysql

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type dayStatsDialect struct{ portable.DayStatsDialect }

func (d *Dialect) DayStats() database.DayStatsDialect { return &dayStatsDialect{} }

func (d *dayStatsDialect) Save(r *database.DayStatsRow) (string, []any) {
	return `INSERT INTO day_stats (` + portable.DayStatsKeyColumns + `, payload, computed_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE scheme = VALUES(scheme), source_rows = VALUES(source_rows),
			hours = VALUES(hours), payload = VALUES(payload), computed_at = VALUES(computed_at)`,
		[]any{r.ClusterID, r.Part, portable.UTCStamp(r.Day), r.Scheme, r.SourceRows, r.Hours, r.Payload, portable.UTCStamp(r.ComputedAt)}
}

var _ database.DayStatsDialect = (*dayStatsDialect)(nil)
