package portable

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type MaintenanceWindowDialect struct{}

const maintenanceWindowColumns = `id, name, cluster_id, namespace, subject, kind, starts_at, ends_at, weekdays, start_time,
	duration_minutes, time_zone, enabled, created_by, created_at, updated_at`

// ContentArgs 能改的各列，顺序与 Insert / Update 里写的一致
func (d *MaintenanceWindowDialect) ContentArgs(w *database.MaintenanceWindow) ([]any, error) {
	days := w.Weekdays
	if days == nil {
		days = []time.Weekday{}
	}
	weekdays, err := json.Marshal(days)
	if err != nil {
		return nil, fmt.Errorf("星期几: %w", err)
	}
	return []any{w.Name, w.ClusterID, w.Namespace, w.Subject, w.Kind, NullableStamp(w.StartsAt), NullableStamp(w.EndsAt),
		string(weekdays), w.StartTime, w.DurationMinutes, w.TimeZone, w.Enabled}, nil
}

func (d *MaintenanceWindowDialect) Update(w *database.MaintenanceWindow, now time.Time) (string, []any, error) {
	args, err := d.ContentArgs(w)
	if err != nil {
		return "", nil, err
	}
	return `UPDATE maintenance_windows SET name = ?, cluster_id = ?, namespace = ?, subject = ?, kind = ?, starts_at = ?, ends_at = ?,
			weekdays = ?, start_time = ?, duration_minutes = ?, time_zone = ?, enabled = ?, updated_at = ? WHERE id = ?`,
		append(args, UTCStamp(now), w.ID), nil
}

func (d *MaintenanceWindowDialect) SelectByID(id int64) (string, []any) {
	return "SELECT " + maintenanceWindowColumns + " FROM maintenance_windows WHERE id = ?", []any{id}
}

func (d *MaintenanceWindowDialect) SelectAll() (string, []any) {
	return "SELECT " + maintenanceWindowColumns + " FROM maintenance_windows ORDER BY id", nil
}

func (d *MaintenanceWindowDialect) Delete(id int64) (string, []any) {
	return "DELETE FROM maintenance_windows WHERE id = ?", []any{id}
}

func (d *MaintenanceWindowDialect) ScanRow(rows *sql.Rows) (*database.MaintenanceWindow, error) {
	w := &database.MaintenanceWindow{}
	var startsAt, endsAt sql.NullString
	var weekdays, createdAt, updatedAt string
	if err := rows.Scan(&w.ID, &w.Name, &w.ClusterID, &w.Namespace, &w.Subject, &w.Kind, &startsAt, &endsAt, &weekdays, &w.StartTime,
		&w.DurationMinutes, &w.TimeZone, &w.Enabled, &w.CreatedBy, &createdAt, &updatedAt); err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(weekdays), &w.Weekdays); err != nil {
		return nil, fmt.Errorf("维护时段 %d 的星期几: %w", w.ID, err)
	}
	w.StartsAt, w.EndsAt = ParseNullableStamp(startsAt), ParseNullableStamp(endsAt)
	w.CreatedAt, w.UpdatedAt = ParseStamp(createdAt), ParseStamp(updatedAt)
	return w, nil
}
