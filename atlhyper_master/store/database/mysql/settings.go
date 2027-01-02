// MySQL SettingsDialect 实现
package mysql

import (
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type settingsDialect struct{ portable.SettingsDialect }

func (d *settingsDialect) SelectByKey(key string) (string, []any) {
	return "SELECT `key`, value, description, updated_at, updated_by FROM settings WHERE `key` = ?", []any{key}
}

func (d *settingsDialect) SelectByPrefix(prefix string) (string, []any) {
	return "SELECT `key`, value, description, updated_at, updated_by FROM settings WHERE `key` LIKE ?", []any{prefix + "%"}
}

func (d *settingsDialect) Upsert(s *database.Setting) (string, []any) {
	query := `INSERT INTO settings (` + keyColumn + `, value, description, updated_at, updated_by)
	VALUES (?, ?, ?, ?, ?)
	ON DUPLICATE KEY UPDATE value = VALUES(value), description = VALUES(description),
		updated_at = VALUES(updated_at), updated_by = VALUES(updated_by)`
	args := []any{s.Key, s.Value, s.Description, portable.UTCStamp(time.Now()), s.UpdatedBy}
	return query, args
}

func (d *settingsDialect) Delete(key string) (string, []any) {
	return "DELETE FROM settings WHERE `key` = ?", []any{key}
}

var _ database.SettingsDialect = (*settingsDialect)(nil)
