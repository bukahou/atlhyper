// MemberDialect 里写法通用的语句：成员名单（users 里的人，表结构见 00114），另写身份内核的口令表与码表（00110）
package portable

import (
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type MemberDialect struct{}

func (MemberDialect) SelectByEmail(email string) (string, []any) {
	return `SELECT ` + UserColumns + ` FROM users WHERE email = ? AND ` + IsPerson, []any{database.NormalizeEmail(email)}
}

func (MemberDialect) SelectByID(id int64) (string, []any) {
	return `SELECT ` + UserColumns + ` FROM users WHERE id = ? AND ` + IsPerson, []any{id}
}

func (MemberDialect) ScanMember(row interface{ Scan(...any) error }) (*database.User, error) {
	return scanUser(row)
}

func (MemberDialect) ClaimLocal(id int64, email string, now time.Time) (string, []any) {
	return `UPDATE users SET registered_at = COALESCE(registered_at, ?) WHERE id = ? AND COALESCE(email, '') = ? AND status = 1 AND ` + IsLocal,
		[]any{UTCStamp(now), id, database.NormalizeEmail(email)}
}

func (MemberDialect) ResetSignIn(id int64, email string, now time.Time) (string, []any) {
	return `UPDATE users SET kind = ?, email = ?, email_verified = 0, registered_at = NULL, internal_id = NULL, upstream = NULL, upstream_email = NULL,
			upstream_email_verified = 0, avatar_url = NULL, updated_at = ?
		WHERE id = ? AND role <> ? AND ` + IsPerson,
		[]any{database.UserKindLocal, NullString(database.NormalizeEmail(email)), UTCStamp(now), id, database.UserRoleAdmin}
}

func (MemberDialect) DeleteIdentities(id int64) (string, []any) {
	return `DELETE FROM user_identities WHERE user_id = ?`, []any{id}
}
