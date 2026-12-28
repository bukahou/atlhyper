// atlhyper_master_v2/database/sqlite/user.go
// SQLite UserDialect 实现
//
// 修改、删除、列表作用于人的两种（本地、第三方）；按 id、按用户名读单个账号不分种类。
// 本地账号的建号与登录见 local_account.go，第三方账号的见 social_account.go，服务账号的读写见 service_account.go。
package sqlite

import (
	"database/sql"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

type userDialect struct{}

// isPerson 人的账号的两种
const isPerson = `kind IN ('` + database.UserKindLocal + `', '` + database.UserKindSocial + `')`

const userColumns = `id, username, display_name, email, email_verified, role, status, kind, upstream, created_at, updated_at, last_login_at, last_login_ip`

// usableAdmin 条件：a 这一行是进得来的管理员 —— 启用着，用外部账号登录的，或设过口令的本地账号。
// 还没凭设定码设口令的不算：码丢了、过期了就没有人进得来
var usableAdmin = fmt.Sprintf(`a.role = %d AND a.status = %d AND (a.kind = '%s' OR (a.kind = '%s' AND EXISTS (
	SELECT 1 FROM idp_local_passwords p WHERE p.user_id = CAST(a.id AS TEXT) AND p.password_hash <> '')))`,
	database.UserRoleAdmin, database.UserStatusActive, database.UserKindSocial, database.UserKindLocal)

// keepsAnAdmin 条件：这一行本来就不是启用中的管理员，或者另外还有进得来的管理员
var keepsAnAdmin = fmt.Sprintf(`(NOT (role = %d AND status = %d) OR EXISTS (SELECT 1 FROM users a WHERE a.id <> users.id AND %s))`,
	database.UserRoleAdmin, database.UserStatusActive, usableAdmin)

// ChangeRole 改完仍是管理员的不用看还剩几个
func (d *userDialect) ChangeRole(id int64, role int) (string, []any) {
	return `UPDATE users SET role = ?, updated_at = ? WHERE id = ? AND ` + isPerson + ` AND (? = ? OR ` + keepsAnAdmin + `)`,
		[]any{role, utcStamp(time.Now()), id, role, database.UserRoleAdmin}
}

func (d *userDialect) ChangeStatus(id int64, status int) (string, []any) {
	return `UPDATE users SET status = ?, updated_at = ? WHERE id = ? AND ` + isPerson + ` AND (? = ? OR ` + keepsAnAdmin + `)`,
		[]any{status, utcStamp(time.Now()), id, status, database.UserStatusActive}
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

func (d *userDialect) SelectUsableAdmins() (string, []any) {
	return "SELECT a.id FROM users a WHERE " + usableAdmin + " ORDER BY a.id", nil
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
