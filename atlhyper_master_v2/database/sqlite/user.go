// atlhyper_master_v2/database/sqlite/user.go
// SQLite UserDialect 实现
//
// 建号、修改、删除、列表与密码登录只作用于人（kind = human）；按 id、按用户名读单个账号不分种类。
// 服务账号的读写见 service_account.go。
package sqlite

import (
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

type userDialect struct{}

const userColumns = `id, username, password_hash, display_name, email, role, status, kind, created_at, updated_at, last_login_at, last_login_ip`

func (d *userDialect) Insert(user *database.User) (string, []any) {
	now := utcStamp(time.Now())
	query := `INSERT INTO users (username, password_hash, display_name, email, role, status, kind, created_at, updated_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`
	args := []any{user.Username, user.PasswordHash, user.DisplayName, user.Email, user.Role, user.Status, database.UserKindHuman, now, now}
	return query, args
}

func (d *userDialect) Update(user *database.User) (string, []any) {
	query := `UPDATE users SET display_name = ?, email = ?, role = ?, status = ?, updated_at = ? WHERE id = ? AND kind = ?`
	args := []any{user.DisplayName, user.Email, user.Role, user.Status, utcStamp(time.Now()), user.ID, database.UserKindHuman}
	return query, args
}

func (d *userDialect) Delete(id int64) (string, []any) {
	return "DELETE FROM users WHERE id = ? AND kind = ?", []any{id, database.UserKindHuman}
}

func (d *userDialect) SelectByID(id int64) (string, []any) {
	return "SELECT " + userColumns + " FROM users WHERE id = ?", []any{id}
}

func (d *userDialect) SelectByUsername(username string) (string, []any) {
	return "SELECT " + userColumns + " FROM users WHERE username = ?", []any{username}
}

// SelectByUsernameForPasswordLogin 只查人的账号，且排除拥有外部身份的：对密码登录而言其余的与「不存在」相同
func (d *userDialect) SelectByUsernameForPasswordLogin(username string) (string, []any) {
	return "SELECT " + userColumns + " FROM users WHERE username = ? AND kind = ?" +
		" AND NOT EXISTS (SELECT 1 FROM user_identities ui WHERE ui.user_id = users.id)", []any{username, database.UserKindHuman}
}

func (d *userDialect) SelectHumans() (string, []any) {
	return "SELECT " + userColumns + " FROM users WHERE kind = ? ORDER BY id", []any{database.UserKindHuman}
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
	var displayName, email sql.NullString
	var lastLoginAt, lastLoginIP sql.NullString
	dest := append(before,
		&user.ID, &user.Username, &user.PasswordHash, &displayName, &email,
		&user.Role, &user.Status, &user.Kind, &createdAt, &updatedAt, &lastLoginAt, &lastLoginIP,
	)
	if err := row.Scan(dest...); err != nil {
		return nil, err
	}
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
