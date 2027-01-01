package sqlite

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

// probeOpenedDialect 每个对外域名第一次怎样的时刻：打开成功、有回应各一张表，写法相同
type probeOpenedDialect struct{ table, column string }

func (d *Dialect) ProbeOpened() database.ProbeOpenedDialect {
	return &probeOpenedDialect{"probe_first_opened", "opened_at"}
}

func (d *Dialect) ProbeAnswered() database.ProbeOpenedDialect {
	return &probeOpenedDialect{"probe_first_answered", "answered_at"}
}

func (d *probeOpenedDialect) SelectByCluster(clusterID string) (string, []any) {
	return fmt.Sprintf(`SELECT host, %s FROM %s WHERE cluster_id = ?`, d.column, d.table), []any{clusterID}
}

// Upsert 时刻存成 UTC 的 RFC 3339，按字面比就是按时间比
func (d *probeOpenedDialect) Upsert(clusterID, host string, openedAt time.Time) (string, []any) {
	return fmt.Sprintf(`INSERT INTO %[1]s (cluster_id, host, %[2]s) VALUES (?, ?, ?)
		ON CONFLICT(cluster_id, host) DO UPDATE SET %[2]s = min(%[2]s, excluded.%[2]s)`, d.table, d.column),
		[]any{clusterID, host, portable.UTCStamp(openedAt)}
}

func (d *probeOpenedDialect) ScanRow(row interface{ Scan(...any) error }) (string, time.Time, error) {
	var host, at string
	if err := row.Scan(&host, &at); err != nil {
		return "", time.Time{}, err
	}
	openedAt, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("%s 的 %s %q: %w", d.table, d.column, at, err)
	}
	return host, openedAt, nil
}

var _ database.ProbeOpenedDialect = (*probeOpenedDialect)(nil)
