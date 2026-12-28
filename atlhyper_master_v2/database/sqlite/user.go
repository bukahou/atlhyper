// atlhyper_master_v2/database/sqlite/user.go
// SQLite UserDialect 实现
//
// 建号与密码登录只作用于本地账号，修改、删除、列表作用于人的两种（本地、第三方）；按 id、按用户名读单个账号不分种类。
// 第三方账号的建号与登录见 social_account.go，服务账号的读写见 service_account.go。
package sqlite

import (
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

type userDialect struct{}

// isPerson 人的账号的两种
const isPerson = `kind IN ('` + database.UserKindLocal + `', '` + database.UserKindSocial + `')`

const userColumns = `id, username, password_hash, display_name, email, role, status, kind, upstream, created_at, updated_at, last_login_at, last_login_ip`

func (d *userDialect) Insert(user *database.User) (string, []any) {
	now := utcStamp(time.Now())
	query := `INSERT INTO users (username, password_hash, display_name, email, role, status, kind, created_at, updated_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`
	args := []any{user.Username, user.PasswordHash, user.DisplayName, user.Email, user.Role, user.Status, database.UserKindLocal, now, now}
	return query, args
}

func (d *userDialect) Update(user *database.User) (string, []any) {
	query := `UPDATE users SET display_name = ?, email = ?, role = ?, status = ?, updated_at = ? WHERE id = ? AND ` + isPerson
	args := []any{user.DisplayName, user.Email, user.Role, user.Status, utcStamp(time.Now()), user.ID}
	return query, args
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

// SelectByUsernameForPasswordLogin 只查本地账号：对密码登录而言其余的与「不存在」相同
func (d *userDialect) SelectByUsernameForPasswordLogin(username string) (string, []any) {
	return "SELECT " + userColumns + " FROM users WHERE username = ? AND kind = ?", []any{username, database.UserKindLocal}
}

func (d *userDialect) SelectPeople() (string, []any) {
	return "SELECT " + userColumns + " FROM users WHERE " + isPerson + " ORDER BY id", nil
}

func (d *userDialect) UpdateLastLogin(id int64, ip string) (string, []any) {
	return "UPDATE users SET last_login_at = ?, last_login_ip = ? WHERE id = ?",
		[]any{utcStamp(time.Now()), ip, id}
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
		&user.ID, &username, &user.PasswordHash, &displayName, &email,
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
