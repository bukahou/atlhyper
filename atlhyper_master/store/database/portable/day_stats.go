package portable

import (
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type DayStatsDialect struct{}

const DayStatsKeyColumns = "cluster_id, part, day, scheme, source_rows, hours"

func (d *DayStatsDialect) Load(clusterID, part string, from, to time.Time) (string, []any) {
	return `SELECT ` + DayStatsKeyColumns + `, payload, computed_at FROM day_stats
		WHERE cluster_id = ? AND part = ? AND day >= ? AND day < ? ORDER BY day`, []any{clusterID, part, UTCStamp(from), UTCStamp(to)}
}

func (d *DayStatsDialect) Keys() (string, []any) {
	return `SELECT ` + DayStatsKeyColumns + ` FROM day_stats`, nil
}

func (d *DayStatsDialect) DeleteBefore(before time.Time) (string, []any) {
	return `DELETE FROM day_stats WHERE day < ?`, []any{UTCStamp(before)}
}

func (d *DayStatsDialect) ScanRow(row interface{ Scan(...any) error }) (database.DayStatsRow, error) {
	var r database.DayStatsRow
	var day, computed string
	if err := row.Scan(&r.ClusterID, &r.Part, &day, &r.Scheme, &r.SourceRows, &r.Hours, &r.Payload, &computed); err != nil {
		return r, err
	}
	var err error
	if r.Day, err = ParseRequiredStamp("day_stats 的 day", day); err != nil {
		return r, err
	}
	r.ComputedAt, err = ParseRequiredStamp("day_stats 的 computed_at", computed)
	return r, err
}

func (d *DayStatsDialect) ScanKey(row interface{ Scan(...any) error }) (database.DayStatsKey, error) {
	var k database.DayStatsKey
	var day string
	if err := row.Scan(&k.ClusterID, &k.Part, &day, &k.Scheme, &k.SourceRows, &k.Hours); err != nil {
		return k, err
	}
	var err error
	k.Day, err = ParseRequiredStamp("day_stats 的 day", day)
	return k, err
}
