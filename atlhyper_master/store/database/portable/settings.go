// SettingsDialect 里写法通用的语句
package portable

import (
	"database/sql"
	"time"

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
	s.UpdatedAt, _ = time.Parse(time.RFC3339, updatedAt)
	return s, nil
}
