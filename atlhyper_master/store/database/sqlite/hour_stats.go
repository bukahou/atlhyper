package sqlite

import (
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type hourStatsDialect struct{}

func (d *Dialect) HourStats() database.HourStatsDialect { return &hourStatsDialect{} }

const hourStatsKeyColumns = "cluster_id, part, hour, scheme, source_rows"

func (d *hourStatsDialect) Save(r *database.HourStatsRow) (string, []any) {
	payload := r.Payload
	if payload == nil {
		payload = []byte{}
	}
	return `INSERT INTO hour_stats (` + hourStatsKeyColumns + `, payload, computed_at) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(cluster_id, part, hour) DO UPDATE SET
			scheme = excluded.scheme, source_rows = excluded.source_rows, payload = excluded.payload, computed_at = excluded.computed_at`,
		[]any{r.ClusterID, r.Part, portable.UTCStamp(r.Hour), r.Scheme, r.SourceRows, payload, portable.UTCStamp(r.ComputedAt)}
}

func (d *hourStatsDialect) Load(clusterID, part string, from, to time.Time) (string, []any) {
	return `SELECT ` + hourStatsKeyColumns + `, payload, computed_at FROM hour_stats
		WHERE cluster_id = ? AND part = ? AND hour >= ? AND hour < ? ORDER BY hour`, []any{clusterID, part, portable.UTCStamp(from), portable.UTCStamp(to)}
}

func (d *hourStatsDialect) Keys() (string, []any) {
	return `SELECT ` + hourStatsKeyColumns + ` FROM hour_stats`, nil
}

func (d *hourStatsDialect) DeleteBefore(part string, before time.Time) (string, []any) {
	return `DELETE FROM hour_stats WHERE part = ? AND hour < ?`, []any{part, portable.UTCStamp(before)}
}

func (d *hourStatsDialect) ScanRow(row interface{ Scan(...any) error }) (database.HourStatsRow, error) {
	var r database.HourStatsRow
	var hour, computed string
	if err := row.Scan(&r.ClusterID, &r.Part, &hour, &r.Scheme, &r.SourceRows, &r.Payload, &computed); err != nil {
		return r, err
	}
	var err error
	if r.Hour, err = portable.ParseRequiredStamp("hour_stats 的 hour", hour); err != nil {
		return r, err
	}
	r.ComputedAt, err = portable.ParseRequiredStamp("hour_stats 的 computed_at", computed)
	return r, err
}

func (d *hourStatsDialect) ScanKey(row interface{ Scan(...any) error }) (database.HourStatsKey, error) {
	var k database.HourStatsKey
	var hour string
	if err := row.Scan(&k.ClusterID, &k.Part, &hour, &k.Scheme, &k.SourceRows); err != nil {
		return k, err
	}
	var err error
	k.Hour, err = portable.ParseRequiredStamp("hour_stats 的 hour", hour)
	return k, err
}

var _ database.HourStatsDialect = (*hourStatsDialect)(nil)
