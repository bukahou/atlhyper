// SQLite ServiceAccountDialect 实现：users 表里 kind = service 的行
//
// 每条语句都带 kind 条件：拿人的 id 调用等同于不存在。列与行扫描与 user.go 共用。
package sqlite

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type serviceAccountDialect struct{ portable.ServiceAccountDialect }

// IsDuplicateUsername 服务账号会撞的唯一约束只有用户名（id 自增，稳定键只有第三方账号有）
func (d *serviceAccountDialect) IsDuplicateUsername(err error) bool {
	return violatesUnique(err)
}

var _ database.ServiceAccountDialect = (*serviceAccountDialect)(nil)
