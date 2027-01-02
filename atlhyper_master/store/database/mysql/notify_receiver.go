// MySQL NotifyReceiverDialect 实现。config 列是密文，本层不接触明文配置
package mysql

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type notifyReceiverDialect struct{ portable.NotifyReceiverDialect }

// IsDuplicateName 这张表的唯一约束只有名字，另一个是自增的编号
func (d *notifyReceiverDialect) IsDuplicateName(err error) bool {
	return violatesUnique(err)
}

var _ database.NotifyReceiverDialect = (*notifyReceiverDialect)(nil)
