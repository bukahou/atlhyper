// atlhyper_master_v2/database/sqlite/member.go
// SQLite MemberDialect 实现：成员名单（users 里的人，表结构见 00114），另写身份内核的口令表与码表（00110）
package sqlite

import (
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type memberDialect struct{}

// Member 方言没有状态
func (d *Dialect) Member() database.MemberDialect { return memberDialect{} }

// unregistered 条件：还没注册的一行，而且进得来。口令另查一次：设口令与记注册时间是先后两条写，中间断了的不能让别人占走
const unregistered = isLocal + ` AND registered_at IS NULL AND status = 1
	AND NOT EXISTS (SELECT 1 FROM idp_local_passwords p WHERE p.user_id = CAST(users.id AS TEXT) AND p.password_hash <> '')`

func (memberDialect) SelectByEmail(email string) (string, []any) {
	return `SELECT ` + userColumns + ` FROM users WHERE email = ? AND ` + isPerson, []any{database.NormalizeEmail(email)}
}

func (memberDialect) SelectByID(id int64) (string, []any) {
	return `SELECT ` + userColumns + ` FROM users WHERE id = ? AND ` + isPerson, []any{id}
}

func (memberDialect) ScanMember(row interface{ Scan(...any) error }) (*database.User, error) {
	return scanUser(row)
}

// Insert 只有唯一约束撞了才跳过，别的约束照样报错
func (memberDialect) Insert(m database.NewMember, now time.Time) (string, []any) {
	stamp := utcStamp(now)
	return `INSERT INTO users (kind, password_hash, email, role, status, added_by_id, added_by, created_at, updated_at)
		VALUES (?, '', ?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING RETURNING id`,
		[]any{database.UserKindLocal, nullString(database.NormalizeEmail(m.Email)), m.Role, database.UserStatusActive, m.AddedByID, m.AddedBy, stamp, stamp}
}

// ClaimExternal 名字按上游给的；原来有账号名的留着
func (memberDialect) ClaimExternal(email string, u *database.SocialUser, now time.Time) (string, []any) {
	stamp := utcStamp(now)
	return `UPDATE users SET kind = ?, internal_id = ?, upstream = ?, display_name = ?, upstream_email = ?, upstream_email_verified = ?, avatar_url = ?,
			email_verified = 0, registered_at = ?, updated_at = ?
		WHERE email = ? AND ` + unregistered + ` RETURNING id`,
		[]any{database.UserKindSocial, nullString(u.InternalID), nullString(u.Upstream), u.DisplayName, nullString(u.Email), boolToInt(u.EmailVerified), nullString(u.AvatarURL),
			stamp, stamp, database.NormalizeEmail(email)}
}

func (memberDialect) ClaimLocal(id int64, email string, now time.Time) (string, []any) {
	return `UPDATE users SET registered_at = COALESCE(registered_at, ?) WHERE id = ? AND COALESCE(email, '') = ? AND status = 1 AND ` + isLocal,
		[]any{utcStamp(now), id, database.NormalizeEmail(email)}
}

func (memberDialect) TakeUnregistered(email string) (string, []any) {
	return `DELETE FROM users WHERE email = ? AND ` + unregistered + ` RETURNING ` + userColumns, []any{database.NormalizeEmail(email)}
}

func (memberDialect) AdoptRow(id int64, from *database.User, open database.OpenUpstreams, now time.Time) (string, []any) {
	upstreams := openArgs(open)
	return `UPDATE users SET email = ?, added_by_id = ?, added_by = ?, updated_at = ?,
			role = CASE WHEN ? = ? OR ` + keepsAnAdmin + ` THEN ? ELSE role END
		WHERE id = ? AND kind = ?`,
		[]any{from.Email, nullID(from.AddedByID), nullString(from.AddedBy), utcStamp(now), from.Role, database.UserRoleAdmin, upstreams[0], upstreams[1], from.Role, id, database.UserKindSocial}
}

func (memberDialect) ResetSignIn(id int64, email string, now time.Time) (string, []any) {
	return `UPDATE users SET kind = ?, email = ?, email_verified = 0, registered_at = NULL, internal_id = NULL, upstream = NULL, upstream_email = NULL,
			upstream_email_verified = 0, avatar_url = NULL, updated_at = ?
		WHERE id = ? AND role <> ? AND ` + isPerson,
		[]any{database.UserKindLocal, nullString(database.NormalizeEmail(email)), utcStamp(now), id, database.UserRoleAdmin}
}

// SwitchToLocal 没有邮箱也没有账号名的（上游没给过邮箱）给他起一个「user-编号」：改成用口令登录之后总要有一个登录名
func (memberDialect) SwitchToLocal(id int64, now time.Time) (string, []any) {
	return `UPDATE users SET kind = ?, username = COALESCE(username, CASE WHEN email IS NULL THEN 'user-' || id END), email_verified = 0, internal_id = NULL, upstream = NULL, upstream_email = NULL, upstream_email_verified = 0, avatar_url = NULL, updated_at = ?
		WHERE id = ? AND kind = ?`, []any{database.UserKindLocal, utcStamp(now), id, database.UserKindSocial}
}

func (memberDialect) DeleteIdentities(id int64) (string, []any) {
	return `DELETE FROM user_identities WHERE user_id = ?`, []any{id}
}

func (memberDialect) DeletePassword(id int64) (string, []any) {
	return `DELETE FROM idp_local_passwords WHERE user_id = CAST(? AS TEXT)`, []any{id}
}

func (memberDialect) DeleteCodes(id int64) (string, []any) {
	return `DELETE FROM idp_local_codes WHERE subject = CAST(? AS TEXT)`, []any{id}
}

func (memberDialect) IsDuplicate(err error) bool { return violatesUnique(err) }

// nullID 编号 0 = 没有
func nullID(id int64) sql.NullInt64 { return sql.NullInt64{Int64: id, Valid: id != 0} }

var _ database.MemberDialect = memberDialect{}
