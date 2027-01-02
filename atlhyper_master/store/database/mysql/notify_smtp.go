// MySQL NotifySMTPDialect 实现（单行表，id 恒为 1；配置列是密文）
package mysql

import (
	"time"

	"AtlHyper/atlhyper_master/store/database/portable"
)

type notifySMTPDialect struct{ portable.NotifySMTPDialect }

func (d *notifySMTPDialect) Upsert(encryptedConfig string, now time.Time) (string, []any) {
	query := `INSERT INTO notify_smtp (id, config, updated_at) VALUES (1, ?, ?)
		ON DUPLICATE KEY UPDATE config = VALUES(config), updated_at = VALUES(updated_at)`
	return query, []any{encryptedConfig, portable.UTCStamp(now)}
}
