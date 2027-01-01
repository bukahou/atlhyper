// SettingsDialect 里写法通用的语句
package portable

import (
	"database/sql"

	"AtlHyper/atlhyper_master/store/database"
)

type SettingsDialect struct{}

func (d *SettingsDialect) ScanRow(rows *sql.Rows) (*database.Setting, error) {
	s := &database.Setting{}
	var updatedAt string
	err := rows.Scan(&s.Key, &s.Value, &s.Description, &updatedAt, &s.UpdatedBy)
	if err != nil {
		return nil, err
	}
	s.UpdatedAt = ParseStamp(updatedAt)
	return s, nil
}
