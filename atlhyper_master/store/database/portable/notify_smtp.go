// NotifySMTPDialect 里写法通用的语句（单行表，id 恒为 1；配置列是密文）
package portable

import (
	"database/sql"
	"time"
)

type NotifySMTPDialect struct{}

func (d *NotifySMTPDialect) Select() (string, []any) {
	return "SELECT config, updated_at FROM notify_smtp WHERE id = 1", nil
}

func (d *NotifySMTPDialect) ScanRow(rows *sql.Rows) (string, time.Time, error) {
	var encryptedConfig, updatedAt string
	if err := rows.Scan(&encryptedConfig, &updatedAt); err != nil {
		return "", time.Time{}, err
	}
	return encryptedConfig, ParseStamp(updatedAt), nil
}
