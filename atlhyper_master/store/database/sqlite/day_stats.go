package sqlite

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type dayStatsDialect struct{}

func (d *Dialect) DayStats() database.DayStatsDialect { return &dayStatsDialect{} }

const dayStatsKeyColumns = "cluster_id, part, day, scheme, source_rows, hours"

func (d *dayStatsDialect) Save(r *database.DayStatsRow) (string, []any) {
	return `INSERT INTO day_stats (` + dayStatsKeyColumns + `, payload, computed_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(cluster_id, part, day) DO UPDATE SET scheme = excluded.scheme, source_rows = excluded.source_rows,
			hours = excluded.hours, payload = excluded.payload, computed_at = excluded.computed_at`,
		[]any{r.ClusterID, r.Part, utcStamp(r.Day), r.Scheme, r.SourceRows, r.Hours, r.Payload, utcStamp(r.ComputedAt)}
}

func (d *dayStatsDialect) Load(clusterID, part string, from, to time.Time) (string, []any) {
	return `SELECT ` + dayStatsKeyColumns + `, payload, computed_at FROM day_stats
		WHERE cluster_id = ? AND part = ? AND day >= ? AND day < ? ORDER BY day`, []any{clusterID, part, utcStamp(from), utcStamp(to)}
}

func (d *dayStatsDialect) Keys() (string, []any) {
	return `SELECT ` + dayStatsKeyColumns + ` FROM day_stats`, nil
}

func (d *dayStatsDialect) DeleteBefore(before time.Time) (string, []any) {
	return `DELETE FROM day_stats WHERE day < ?`, []any{utcStamp(before)}
}

func (d *dayStatsDialect) ScanRow(row interface{ Scan(...any) error }) (database.DayStatsRow, error) {
	var r database.DayStatsRow
	var day, computed string
	if err := row.Scan(&r.ClusterID, &r.Part, &day, &r.Scheme, &r.SourceRows, &r.Hours, &r.Payload, &computed); err != nil {
		return r, err
	}
	var err error
	if r.Day, err = dayStatsTime("day", day); err != nil {
		return r, err
	}
	r.ComputedAt, err = dayStatsTime("computed_at", computed)
	return r, err
}

func (d *dayStatsDialect) ScanKey(row interface{ Scan(...any) error }) (database.DayStatsKey, error) {
	var k database.DayStatsKey
	var day string
	if err := row.Scan(&k.ClusterID, &k.Part, &day, &k.Scheme, &k.SourceRows, &k.Hours); err != nil {
		return k, err
	}
	var err error
	k.Day, err = dayStatsTime("day", day)
	return k, err
}

func dayStatsTime(column, s string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return t, fmt.Errorf("day_stats 的 %s %q: %w", column, s, err)
	}
	return t, nil
}

var _ database.DayStatsDialect = (*dayStatsDialect)(nil)
