// SQLite NotifyReceiverDialect 实现。config 列是密文，本层不接触明文配置
package sqlite

import (
	"strings"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type notifyReceiverDialect struct{ portable.NotifyReceiverDialect }

// IsDuplicateName SQLite 的唯一约束冲突文案形如 "UNIQUE constraint failed: notify_receivers.name"
func (d *notifyReceiverDialect) IsDuplicateName(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed: notify_receivers.name")
}

var _ database.NotifyReceiverDialect = (*notifyReceiverDialect)(nil)
