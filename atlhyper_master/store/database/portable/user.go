// UserDialect 里写法通用的语句
//
// 修改、删除、列表作用于人的两种（本地、第三方）；按 id、按用户名读单个账号不分种类。
// 名单见 member.go，本地账号的登录见 local_account.go，第三方账号的见 social_account.go，服务账号的读写见 service_account.go。
package portable

import (
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type UserDialect struct{}

// IsPerson 人的账号的两种
const IsPerson = `kind IN ('` + database.UserKindLocal + `', '` + database.UserKindSocial + `')`

const UserColumns = `id, username, display_name, email, email_verified, role, status, kind, upstream, created_at, updated_at, last_login_at, last_login_ip, registered_at, added_by_id, added_by`

func (d *UserDialect) Delete(id int64) (string, []any) {
	return "DELETE FROM users WHERE id = ? AND " + IsPerson, []any{id}
}

func (d *UserDialect) DeleteIdentities(id int64) (string, []any) {
	return "DELETE FROM user_identities WHERE user_id = ? AND EXISTS (SELECT 1 FROM users WHERE users.id = user_identities.user_id AND " + IsPerson + ")", []any{id}
}

func (d *UserDialect) SelectByID(id int64) (string, []any) {
	return "SELECT " + UserColumns + " FROM users WHERE id = ?", []any{id}
}

func (d *UserDialect) SelectByUsername(username string) (string, []any) {
	return "SELECT " + UserColumns + " FROM users WHERE username = ?", []any{username}
}

func (d *UserDialect) SelectPeople() (string, []any) {
	return "SELECT " + UserColumns + " FROM users WHERE " + IsPerson + " ORDER BY id", nil
}

func (d *UserDialect) ScanRow(rows *sql.Rows) (*database.User, error) {
	return scanUser(rows)
}

// scanUser 按 userColumns 的顺序扫描一个用户；before 是排在用户列之前的其它列（联表查询用）
func scanUser(row interface{ Scan(...any) error }, before ...any) (*database.User, error) {
	user := &database.User{}
	var createdAt, updatedAt string
	var username, displayName, email, upstream, addedBy sql.NullString
	var lastLoginAt, lastLoginIP, registeredAt sql.NullString
	var addedByID sql.NullInt64
	dest := append(before,
		&user.ID, &username, &displayName, &email, &user.EmailVerified,
		&user.Role, &user.Status, &user.Kind, &upstream, &createdAt, &updatedAt, &lastLoginAt, &lastLoginIP,
		&registeredAt, &addedByID, &addedBy,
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
	user.RegisteredAt = ParseNullableStamp(registeredAt)
	user.AddedByID, user.AddedBy = addedByID.Int64, addedBy.String
	return user, nil
}
