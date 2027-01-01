package portable

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type ServiceColorDialect struct{}

const ServiceColorCols = `cluster_id, app, service, color, last_seen`

func (ServiceColorDialect) SelectAll() (string, []any) {
	return `SELECT ` + ServiceColorCols + ` FROM service_colors`, nil
}

func (ServiceColorDialect) Delete(c database.ServiceColor) (string, []any) {
	return `DELETE FROM service_colors WHERE cluster_id = ? AND app = ? AND service = ?`, []any{c.ClusterID, c.App, c.Service}
}

func (ServiceColorDialect) ScanRow(row interface{ Scan(...any) error }) (database.ServiceColor, error) {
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
