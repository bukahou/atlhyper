// SQLite NotifySMTPDialect 实现（单行表，id 恒为 1；配置列是密文）
package sqlite

import (
	"time"

	"AtlHyper/atlhyper_master/store/database/portable"
)

type notifySMTPDialect struct{ portable.NotifySMTPDialect }

func (d *notifySMTPDialect) Upsert(encryptedConfig string, now time.Time) (string, []any) {
	query := `INSERT INTO notify_smtp (id, config, updated_at) VALUES (1, ?, ?)
		ON CONFLICT(id) DO UPDATE SET config = excluded.config, updated_at = excluded.updated_at`
	return query, []any{encryptedConfig, portable.UTCStamp(now)}
}
