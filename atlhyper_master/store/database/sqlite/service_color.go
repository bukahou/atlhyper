package sqlite

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type serviceColorDialect struct{}

func (d *Dialect) ServiceColor() database.ServiceColorDialect { return serviceColorDialect{} }

const serviceColorCols = `cluster_id, app, service, color, last_seen`

func (serviceColorDialect) SelectAll() (string, []any) {
	return `SELECT ` + serviceColorCols + ` FROM service_colors`, nil
}

func (serviceColorDialect) Upsert(c database.ServiceColor) (string, []any) {
	return `INSERT INTO service_colors (` + serviceColorCols + `) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(cluster_id, app, service) DO UPDATE SET color = excluded.color, last_seen = excluded.last_seen`,
		[]any{c.ClusterID, c.App, c.Service, c.Color, portable.UTCStamp(c.LastSeen)}
}

func (serviceColorDialect) Delete(c database.ServiceColor) (string, []any) {
	return `DELETE FROM service_colors WHERE cluster_id = ? AND app = ? AND service = ?`, []any{c.ClusterID, c.App, c.Service}
}

func (serviceColorDialect) ScanRow(row interface{ Scan(...any) error }) (database.ServiceColor, error) {
	var c database.ServiceColor
	var lastSeen string
	if err := row.Scan(&c.ClusterID, &c.App, &c.Service, &c.Color, &lastSeen); err != nil {
		return c, err
	}
	var err error
	if c.LastSeen, err = time.Parse(time.RFC3339, lastSeen); err != nil {
		return c, fmt.Errorf("服务颜色的 last_seen %q: %w", lastSeen, err)
	}
	return c, nil
}
