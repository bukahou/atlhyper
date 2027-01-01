package portable

import (
	"fmt"
	"time"
)

// ProbeOpenedDialect 每个对外域名第一次怎样的时刻：打开成功、有回应各一张表，写法相同
type ProbeOpenedDialect struct{ Table, Column string }

func (d *ProbeOpenedDialect) SelectByCluster(clusterID string) (string, []any) {
	return fmt.Sprintf(`SELECT host, %s FROM %s WHERE cluster_id = ?`, d.Column, d.Table), []any{clusterID}
}

func (d *ProbeOpenedDialect) ScanRow(row interface{ Scan(...any) error }) (string, time.Time, error) {
	var host, at string
	if err := row.Scan(&host, &at); err != nil {
		return "", time.Time{}, err
	}
	openedAt, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("%s 的 %s %q: %w", d.Table, d.Column, at, err)
	}
	return host, openedAt, nil
}
