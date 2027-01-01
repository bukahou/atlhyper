package portable

import (
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type HourStatsDialect struct{}

const HourStatsKeyColumns = "cluster_id, part, hour, scheme, source_rows"

func (d *HourStatsDialect) Load(clusterID, part string, from, to time.Time) (string, []any) {
	return `SELECT ` + HourStatsKeyColumns + `, payload, computed_at FROM hour_stats
		WHERE cluster_id = ? AND part = ? AND hour >= ? AND hour < ? ORDER BY hour`, []any{clusterID, part, UTCStamp(from), UTCStamp(to)}
}

func (d *HourStatsDialect) Keys() (string, []any) {
	return `SELECT ` + HourStatsKeyColumns + ` FROM hour_stats`, nil
}

func (d *HourStatsDialect) DeleteBefore(part string, before time.Time) (string, []any) {
	return `DELETE FROM hour_stats WHERE part = ? AND hour < ?`, []any{part, UTCStamp(before)}
}

func (d *HourStatsDialect) ScanRow(row interface{ Scan(...any) error }) (database.HourStatsRow, error) {
	var r database.HourStatsRow
	var hour, computed string
	if err := row.Scan(&r.ClusterID, &r.Part, &hour, &r.Scheme, &r.SourceRows, &r.Payload, &computed); err != nil {
		return r, err
	}
	var err error
	if r.Hour, err = ParseRequiredStamp("hour_stats 的 hour", hour); err != nil {
		return r, err
	}
	r.ComputedAt, err = ParseRequiredStamp("hour_stats 的 computed_at", computed)
	return r, err
}

func (d *HourStatsDialect) ScanKey(row interface{ Scan(...any) error }) (database.HourStatsKey, error) {
	var k database.HourStatsKey
	var hour string
	if err := row.Scan(&k.ClusterID, &k.Part, &hour, &k.Scheme, &k.SourceRows); err != nil {
		return k, err
	}
	var err error
	k.Hour, err = ParseRequiredStamp("hour_stats 的 hour", hour)
	return k, err
}
