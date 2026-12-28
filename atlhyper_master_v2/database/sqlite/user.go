// atlhyper_master_v2/database/sqlite/user.go
// SQLite UserDialect 实现
//
// 修改、删除、列表作用于人的两种（本地、第三方）；按 id、按用户名读单个账号不分种类。
// 本地账号的建号与登录见 local_account.go，第三方账号的见 social_account.go，服务账号的读写见 service_account.go。
package sqlite

import (
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

type userDialect struct{}

// isPerson 人的账号的两种
const isPerson = `kind IN ('` + database.UserKindLocal + `', '` + database.UserKindSocial + `')`

const userColumns = `id, username, display_name, email, email_verified, role, status, kind, upstream, created_at, updated_at, last_login_at, last_login_ip`

// keepsAnAdmin 条件：这一行不是「最后一个启用中的管理员」
const keepsAnAdmin = `(NOT (role = ? AND status = ?) OR (SELECT COUNT(*) FROM users WHERE ` + isPerson + ` AND role = ? AND status = ?) > 1)`

var activeAdmin = []any{database.UserRoleAdmin, database.UserStatusActive, database.UserRoleAdmin, database.UserStatusActive}

// ChangeRole 改完仍是管理员的不用看还剩几个
func (d *userDialect) ChangeRole(id int64, role int) (string, []any) {
	return `UPDATE users SET role = ?, updated_at = ? WHERE id = ? AND ` + isPerson + ` AND (? = ? OR ` + keepsAnAdmin + `)`,
		append([]any{role, utcStamp(time.Now()), id, role, database.UserRoleAdmin}, activeAdmin...)
}

func (d *userDialect) ChangeStatus(id int64, status int) (string, []any) {
	return `UPDATE users SET status = ?, updated_at = ? WHERE id = ? AND ` + isPerson + ` AND (? = ? OR ` + keepsAnAdmin + `)`,
		append([]any{status, utcStamp(time.Now()), id, status, database.UserStatusActive}, activeAdmin...)
}

func (d *userDialect) Delete(id int64) (string, []any) {
	return "DELETE FROM users WHERE id = ? AND " + isPerson, []any{id}
}

func (d *userDialect) DeleteIdentities(id int64) (string, []any) {
	return "DELETE FROM user_identities WHERE user_id = ? AND EXISTS (SELECT 1 FROM users WHERE users.id = user_identities.user_id AND " + isPerson + ")", []any{id}
}

func (d *userDialect) SelectByID(id int64) (string, []any) {
	return "SELECT " + userColumns + " FROM users WHERE id = ?", []any{id}
}

func (d *userDialect) SelectByUsername(username string) (string, []any) {
	return "SELECT " + userColumns + " FROM users WHERE username = ?", []any{username}
}

func (d *userDialect) SelectPeople() (string, []any) {
	return "SELECT " + userColumns + " FROM users WHERE " + isPerson + " ORDER BY id", nil
}

func (d *userDialect) ScanRow(rows *sql.Rows) (*database.User, error) {
	return scanUser(rows)
}

// scanUser 按 userColumns 的顺序扫描一个用户；before 是排在用户列之前的其它列（联表查询用）
func scanUser(row interface{ Scan(...any) error }, before ...any) (*database.User, error) {
	user := &database.User{}
	var createdAt, updatedAt string
	var username, displayName, email, upstream sql.NullString
	var lastLoginAt, lastLoginIP sql.NullString
	dest := append(before,
		&user.ID, &username, &displayName, &email, &user.EmailVerified,
		&user.Role, &user.Status, &user.Kind, &upstream, &createdAt, &updatedAt, &lastLoginAt, &lastLoginIP,
	)
	if err := row.Scan(dest...); err != nil {
		return nil, err
	}
	user.Username = username.String
	user.Upstream = upstream.String
	user.DisplayName = displayName.String
	user.Email = email.String
	user.CreatedAt, _ = time.Parse(time.RFC3339, createdAt)
	user.UpdatedAt, _ = time.Parse(time.RFC3339, updatedAt)
	if lastLoginAt.Valid {
		t, _ := time.Parse(time.RFC3339, lastLoginAt.String)
		user.LastLoginAt = &t
	}
	user.LastLoginIP = lastLoginIP.String
	return user, nil
}

var _ database.UserDialect = (*userDialect)(nil)
