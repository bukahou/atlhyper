package sqlite

import (
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type maintenanceWindowDialect struct {
	portable.MaintenanceWindowDialect
}

// MaintenanceWindow 见 database.Dialect
func (d *Dialect) MaintenanceWindow() database.MaintenanceWindowDialect {
	return &maintenanceWindowDialect{}
}

func (d *maintenanceWindowDialect) Insert(w *database.MaintenanceWindow, limit int, now time.Time) (string, []any, error) {
	args, err := d.ContentArgs(w)
	if err != nil {
		return "", nil, err
	}
	return `INSERT INTO maintenance_windows (name, cluster_id, namespace, subject, kind, starts_at, ends_at, weekdays, start_time,
			duration_minutes, time_zone, enabled, created_by, created_at, updated_at)
		SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ? WHERE (SELECT COUNT(*) FROM maintenance_windows) < ?`,
		append(args, w.CreatedBy, portable.UTCStamp(now), portable.UTCStamp(now), limit), nil
}

var _ database.MaintenanceWindowDialect = (*maintenanceWindowDialect)(nil)
