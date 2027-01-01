// ServiceAccountDialect 里写法通用的语句：users 表里 kind = service 的行
//
// 每条语句都带 kind 条件：拿人的 id 调用等同于不存在。列与行扫描与 user.go 共用。
package portable

import (
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type ServiceAccountDialect struct {
	users UserDialect
}

func (d *ServiceAccountDialect) Insert(account *database.User, now time.Time) (string, []any) {
	stamp := UTCStamp(now)
	return `INSERT INTO users (username, password_hash, display_name, email, role, status, kind, created_at, updated_at)
	VALUES (?, ?, ?, '', ?, ?, ?, ?, ?)`,
		[]any{account.Username, database.ServiceAccountPasswordHash, account.DisplayName, account.Role, account.Status,
			database.UserKindService, stamp, stamp}
}

func (d *ServiceAccountDialect) SelectAll() (string, []any) {
	return "SELECT " + UserColumns + " FROM users WHERE kind = ? ORDER BY username", []any{database.UserKindService}
}

func (d *ServiceAccountDialect) SelectByID(id int64) (string, []any) {
	return "SELECT " + UserColumns + " FROM users WHERE id = ? AND kind = ?", []any{id, database.UserKindService}
}

func (d *ServiceAccountDialect) Update(account *database.User, now time.Time) (string, []any) {
	return `UPDATE users SET display_name = ?, role = ?, status = ?, updated_at = ? WHERE id = ? AND kind = ?`,
		[]any{account.DisplayName, account.Role, account.Status, UTCStamp(now), account.ID, database.UserKindService}
}

func (d *ServiceAccountDialect) Delete(id int64) (string, []any) {
	return "DELETE FROM users WHERE id = ? AND kind = ?", []any{id, database.UserKindService}
}

func (d *ServiceAccountDialect) ScanRow(rows *sql.Rows) (*database.User, error) {
	return d.users.ScanRow(rows)
}
