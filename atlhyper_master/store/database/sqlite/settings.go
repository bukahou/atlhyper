// SQLite SettingsDialect 实现
package sqlite

import (
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type settingsDialect struct{ portable.SettingsDialect }

func (d *settingsDialect) SelectByKey(key string) (string, []any) {
	return "SELECT key, value, description, updated_at, updated_by FROM settings WHERE key = ?", []any{key}
}

func (d *settingsDialect) SelectByPrefix(prefix string) (string, []any) {
	return "SELECT key, value, description, updated_at, updated_by FROM settings WHERE key LIKE ?", []any{prefix + "%"}
}

func (d *settingsDialect) Upsert(s *database.Setting) (string, []any) {
	query := `INSERT INTO settings (key, value, description, updated_at, updated_by)
	VALUES (?, ?, ?, ?, ?)
	ON CONFLICT(key) DO UPDATE SET value = excluded.value, description = excluded.description,
		updated_at = excluded.updated_at, updated_by = excluded.updated_by`
	args := []any{s.Key, s.Value, s.Description, portable.UTCStamp(time.Now()), s.UpdatedBy}
	return query, args
}

func (d *settingsDialect) Delete(key string) (string, []any) {
	return "DELETE FROM settings WHERE key = ?", []any{key}
}

var _ database.SettingsDialect = (*settingsDialect)(nil)
