// atlhyper_master_v2/database/sqlite/local_account.go
// SQLite LocalAccountDialect 实现：users 表里 kind = local 的行；另只读身份内核的口令表与计数表（表结构见 00110）
//
// 读写账号的语句都带 kind 条件：拿第三方账号或服务账号的 id 调用等同于不存在。
package sqlite

import (
	"strings"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type localAccountDialect struct{}

// LocalAccount 方言没有状态
func (d *Dialect) LocalAccount() database.LocalAccountDialect { return localAccountDialect{} }

const isLocal = `kind = '` + database.UserKindLocal + `'`

func (localAccountDialect) SelectByID(id int64) (string, []any) {
	return `SELECT ` + userColumns + ` FROM users WHERE id = ? AND ` + isLocal, []any{id}
}

func (localAccountDialect) SelectByUsername(username string) (string, []any) {
	return `SELECT ` + userColumns + ` FROM users WHERE username = ? AND ` + isLocal, []any{username}
}

func (localAccountDialect) SelectByVerifiedEmail(email string) (string, []any) {
	return `SELECT ` + userColumns + ` FROM users WHERE email = ? AND email_verified = 1 AND ` + isLocal, []any{database.NormalizeEmail(email)}
}

func (localAccountDialect) ScanUser(row interface{ Scan(...any) error }) (*database.User, error) {
	return scanUser(row)
}

// Insert 口令不写在这里：password_hash 为空串
func (localAccountDialect) Insert(u *database.User, now time.Time) (string, []any) {
	stamp := utcStamp(now)
	return `INSERT INTO users (kind, username, password_hash, display_name, email, email_verified, role, status, registered_at, created_at, updated_at)
		VALUES (?, ?, '', ?, ?, ?, ?, ?, ?, ?, ?)`,
		[]any{database.UserKindLocal, nullString(u.Username), u.DisplayName, nullString(database.NormalizeEmail(u.Email)), boolToInt(u.EmailVerified), u.Role, u.Status, stamp, stamp, stamp}
}

func (localAccountDialect) SetUsername(id int64, username string, now time.Time) (string, []any) {
	return `UPDATE users SET username = ?, updated_at = ? WHERE id = ? AND ` + isLocal, []any{username, utcStamp(now), id}
}

func (localAccountDialect) SetEmail(id int64, email string, verified bool, now time.Time) (string, []any) {
	return `UPDATE users SET email = ?, email_verified = ?, updated_at = ? WHERE id = ? AND ` + isLocal,
		[]any{nullString(database.NormalizeEmail(email)), boolToInt(verified), utcStamp(now), id}
}

func (localAccountDialect) UseEmailToSignIn(id int64, email string, now time.Time) (string, []any) {
	return `UPDATE users SET email_verified = 1, updated_at = ? WHERE id = ? AND email = ? AND status = 1 AND ` + isLocal, []any{utcStamp(now), id, database.NormalizeEmail(email)}
}

func (localAccountDialect) AddEmail(id int64, email string, now time.Time) (string, []any) {
	return `UPDATE users SET email = ?, email_verified = 1, updated_at = ? WHERE id = ? AND (email IS NULL OR email_verified = 0) AND ` + isLocal,
		[]any{database.NormalizeEmail(email), utcStamp(now), id}
}

func (localAccountDialect) SetDisplayName(id int64, name string, now time.Time) (string, []any) {
	return `UPDATE users SET display_name = ?, updated_at = ? WHERE id = ? AND ` + isLocal + ` AND NOT EXISTS (
		SELECT 1 FROM users o WHERE o.id <> users.id AND lower(?) IN (lower(o.username), lower(o.display_name)))`, []any{name, utcStamp(now), id, name}
}

func (localAccountDialect) Disable(id int64, now time.Time) (string, []any) {
	return `UPDATE users SET status = ?, updated_at = ? WHERE id = ? AND ` + isLocal, []any{database.UserStatusDisabled, utcStamp(now), id}
}

func (localAccountDialect) Delete(id int64) (string, []any) {
	return `DELETE FROM users WHERE id = ? AND ` + isLocal, []any{id}
}

func (localAccountDialect) RecordSignIn(id int64, ip string, now time.Time) (string, []any) {
	// 登得进来就是注册过：设第一个口令时没记上的在这里补
	return `UPDATE users SET last_login_at = ?, last_login_ip = ?, registered_at = COALESCE(registered_at, ?) WHERE id = ? AND ` + isLocal, []any{utcStamp(now), ip, utcStamp(now), id}
}

func (localAccountDialect) CountByUsername(username string) (string, []any) {
	return `SELECT COUNT(*) FROM users WHERE username = ?`, []any{username}
}

func (localAccountDialect) SelectPasswordHolders() (string, []any) {
	return `SELECT users.id FROM users JOIN idp_local_passwords p ON p.user_id = CAST(users.id AS TEXT) WHERE p.password_hash <> '' AND ` + isLocal, nil
}

func (localAccountDialect) SelectSignInCounters(keys []string) (string, []any) {
	args := make([]any, len(keys))
	for i, k := range keys {
		args[i] = k
	}
	return `SELECT counter_key, fail_count, first_fail_at, decay_from FROM idp_local_counters
		WHERE dimension = 'account' AND counter_key IN (?` + strings.Repeat(", ?", len(keys)-1) + `)`, args
}

func (localAccountDialect) IsDuplicate(err error) bool { return violatesUnique(err) }

var _ database.LocalAccountDialect = localAccountDialect{}
