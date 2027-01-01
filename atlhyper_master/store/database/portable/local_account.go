// LocalAccountDialect 里写法通用的语句：users 表里 kind = local 的行；另只读身份内核的口令表与计数表（表结构见 00110）
//
// 读写账号的语句都带 kind 条件：拿第三方账号或服务账号的 id 调用等同于不存在。
package portable

import (
	"strings"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type LocalAccountDialect struct{}

const IsLocal = `kind = '` + database.UserKindLocal + `'`

func (LocalAccountDialect) SelectByID(id int64) (string, []any) {
	return `SELECT ` + UserColumns + ` FROM users WHERE id = ? AND ` + IsLocal, []any{id}
}

func (LocalAccountDialect) SelectByUsername(username string) (string, []any) {
	return `SELECT ` + UserColumns + ` FROM users WHERE username = ? AND ` + IsLocal, []any{username}
}

func (LocalAccountDialect) SelectByVerifiedEmail(email string) (string, []any) {
	return `SELECT ` + UserColumns + ` FROM users WHERE email = ? AND email_verified = 1 AND ` + IsLocal, []any{database.NormalizeEmail(email)}
}

func (LocalAccountDialect) ScanUser(row interface{ Scan(...any) error }) (*database.User, error) {
	return scanUser(row)
}

// Insert 口令不写在这里：password_hash 为空串
func (LocalAccountDialect) Insert(u *database.User, now time.Time) (string, []any) {
	stamp := UTCStamp(now)
	return `INSERT INTO users (kind, username, password_hash, display_name, email, email_verified, role, status, registered_at, created_at, updated_at)
		VALUES (?, ?, '', ?, ?, ?, ?, ?, ?, ?, ?)`,
		[]any{database.UserKindLocal, NullString(u.Username), u.DisplayName, NullString(database.NormalizeEmail(u.Email)), BoolToInt(u.EmailVerified), u.Role, u.Status, stamp, stamp, stamp}
}

func (LocalAccountDialect) SetUsername(id int64, username string, now time.Time) (string, []any) {
	return `UPDATE users SET username = ?, updated_at = ? WHERE id = ? AND ` + IsLocal, []any{username, UTCStamp(now), id}
}

func (LocalAccountDialect) SetEmail(id int64, email string, verified bool, now time.Time) (string, []any) {
	return `UPDATE users SET email = ?, email_verified = ?, updated_at = ? WHERE id = ? AND ` + IsLocal,
		[]any{NullString(database.NormalizeEmail(email)), BoolToInt(verified), UTCStamp(now), id}
}

func (LocalAccountDialect) UseEmailToSignIn(id int64, email string, now time.Time) (string, []any) {
	return `UPDATE users SET email_verified = 1, updated_at = ? WHERE id = ? AND email = ? AND status = 1 AND ` + IsLocal, []any{UTCStamp(now), id, database.NormalizeEmail(email)}
}

func (LocalAccountDialect) AddEmail(id int64, email string, now time.Time) (string, []any) {
	return `UPDATE users SET email = ?, email_verified = 1, updated_at = ? WHERE id = ? AND (email IS NULL OR email_verified = 0) AND ` + IsLocal,
		[]any{database.NormalizeEmail(email), UTCStamp(now), id}
}

func (LocalAccountDialect) Disable(id int64, now time.Time) (string, []any) {
	return `UPDATE users SET status = ?, updated_at = ? WHERE id = ? AND ` + IsLocal, []any{database.UserStatusDisabled, UTCStamp(now), id}
}

func (LocalAccountDialect) Delete(id int64) (string, []any) {
	return `DELETE FROM users WHERE id = ? AND ` + IsLocal, []any{id}
}

func (LocalAccountDialect) RecordSignIn(id int64, ip string, now time.Time) (string, []any) {
	// 登得进来就是注册过：设第一个口令时没记上的在这里补
	return `UPDATE users SET last_login_at = ?, last_login_ip = ?, registered_at = COALESCE(registered_at, ?) WHERE id = ? AND ` + IsLocal, []any{UTCStamp(now), ip, UTCStamp(now), id}
}

func (LocalAccountDialect) CountByUsername(username string) (string, []any) {
	return `SELECT COUNT(*) FROM users WHERE username = ?`, []any{username}
}

func (LocalAccountDialect) SelectSignInCounters(keys []string) (string, []any) {
	args := make([]any, len(keys))
	for i, k := range keys {
		args[i] = k
	}
	return `SELECT counter_key, fail_count, first_fail_at, decay_from FROM idp_local_counters
		WHERE dimension = 'account' AND counter_key IN (?` + strings.Repeat(", ?", len(keys)-1) + `)`, args
}
