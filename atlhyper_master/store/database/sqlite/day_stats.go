package sqlite

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type dayStatsDialect struct{ portable.DayStatsDialect }

func (d *Dialect) DayStats() database.DayStatsDialect { return &dayStatsDialect{} }

func (d *dayStatsDialect) Save(r *database.DayStatsRow) (string, []any) {
	return `INSERT INTO day_stats (` + portable.DayStatsKeyColumns + `, payload, computed_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(cluster_id, part, day) DO UPDATE SET scheme = excluded.scheme, source_rows = excluded.source_rows,
			hours = excluded.hours, payload = excluded.payload, computed_at = excluded.computed_at`,
		[]any{r.ClusterID, r.Part, portable.UTCStamp(r.Day), r.Scheme, r.SourceRows, r.Hours, r.Payload, portable.UTCStamp(r.ComputedAt)}
}

var _ database.DayStatsDialect = (*dayStatsDialect)(nil)
