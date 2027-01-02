// MySQL LocalAccountDialect 实现：users 表里 kind = local 的行；另只读身份内核的口令表与计数表（表结构见 00110）
//
// 读写账号的语句都带 kind 条件：拿第三方账号或服务账号的 id 调用等同于不存在。
package mysql

import (
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type localAccountDialect struct{ portable.LocalAccountDialect }

// LocalAccount 方言没有状态
func (d *Dialect) LocalAccount() database.LocalAccountDialect { return localAccountDialect{} }

func (localAccountDialect) SetDisplayName(id int64, name string, now time.Time) (string, []any) {
	return `UPDATE users SET display_name = ?, updated_at = ? WHERE id = ? AND ` + portable.IsLocal + ` AND NOT EXISTS (
		SELECT 1 FROM (SELECT DISTINCT id, username, display_name FROM users) o WHERE o.id <> users.id AND lower(?) IN (lower(o.username), lower(o.display_name)))`, []any{name, portable.UTCStamp(now), id, name}
}

func (localAccountDialect) SelectPasswordHolders() (string, []any) {
	return `SELECT users.id FROM users JOIN idp_local_passwords p ON p.user_id = CAST(users.id AS CHAR) WHERE p.password_hash <> '' AND ` + portable.IsLocal, nil
}

func (localAccountDialect) IsDuplicate(err error) bool { return violatesUnique(err) }

var _ database.LocalAccountDialect = localAccountDialect{}
