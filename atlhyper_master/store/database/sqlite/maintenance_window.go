package sqlite

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// MaintenanceWindow 见 database.Dialect
func (d *Dialect) MaintenanceWindow() database.MaintenanceWindowDialect {
	return &maintenanceWindowDialect{}
}

type maintenanceWindowDialect struct{}

const maintenanceWindowColumns = `id, name, cluster_id, namespace, subject, kind, starts_at, ends_at, weekdays, start_time,
	duration_minutes, time_zone, enabled, created_by, created_at, updated_at`

// contentArgs 能改的各列，顺序与 Insert / Update 里写的一致
func (d *maintenanceWindowDialect) contentArgs(w *database.MaintenanceWindow) ([]any, error) {
	days := w.Weekdays
	if days == nil {
		days = []time.Weekday{}
	}
	weekdays, err := json.Marshal(days)
	if err != nil {
		return nil, fmt.Errorf("星期几: %w", err)
	}
	return []any{w.Name, w.ClusterID, w.Namespace, w.Subject, w.Kind, nullableStamp(w.StartsAt), nullableStamp(w.EndsAt),
		string(weekdays), w.StartTime, w.DurationMinutes, w.TimeZone, w.Enabled}, nil
}

func (d *maintenanceWindowDialect) Insert(w *database.MaintenanceWindow, limit int, now time.Time) (string, []any, error) {
	args, err := d.contentArgs(w)
	if err != nil {
		return "", nil, err
	}
	return `INSERT INTO maintenance_windows (name, cluster_id, namespace, subject, kind, starts_at, ends_at, weekdays, start_time,
			duration_minutes, time_zone, enabled, created_by, created_at, updated_at)
		SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ? WHERE (SELECT COUNT(*) FROM maintenance_windows) < ?`,
		append(args, w.CreatedBy, utcStamp(now), utcStamp(now), limit), nil
}

func (d *maintenanceWindowDialect) Update(w *database.MaintenanceWindow, now time.Time) (string, []any, error) {
	args, err := d.contentArgs(w)
	if err != nil {
		return "", nil, err
	}
	return `UPDATE maintenance_windows SET name = ?, cluster_id = ?, namespace = ?, subject = ?, kind = ?, starts_at = ?, ends_at = ?,
			weekdays = ?, start_time = ?, duration_minutes = ?, time_zone = ?, enabled = ?, updated_at = ? WHERE id = ?`,
		append(args, utcStamp(now), w.ID), nil
}

func (d *maintenanceWindowDialect) SelectByID(id int64) (string, []any) {
	return "SELECT " + maintenanceWindowColumns + " FROM maintenance_windows WHERE id = ?", []any{id}
}

func (d *maintenanceWindowDialect) SelectAll() (string, []any) {
	return "SELECT " + maintenanceWindowColumns + " FROM maintenance_windows ORDER BY id", nil
}

func (d *maintenanceWindowDialect) Delete(id int64) (string, []any) {
	return "DELETE FROM maintenance_windows WHERE id = ?", []any{id}
}

func (d *maintenanceWindowDialect) ScanRow(rows *sql.Rows) (*database.MaintenanceWindow, error) {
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
	w.StartsAt, w.EndsAt = parseNullableStamp(startsAt), parseNullableStamp(endsAt)
	w.CreatedAt, w.UpdatedAt = parseStamp(createdAt), parseStamp(updatedAt)
	return w, nil
}

var _ database.MaintenanceWindowDialect = (*maintenanceWindowDialect)(nil)
