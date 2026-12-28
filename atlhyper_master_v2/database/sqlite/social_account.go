// atlhyper_master_v2/database/sqlite/social_account.go
// SQLite SocialAccountDialect 实现：users 表里 kind = social 的行，与它们的外部身份
//
// 读写账号的语句都带 kind 条件：拿本地账号或服务账号的 id 调用等同于不存在。
package sqlite

import (
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

type socialAccountDialect struct{}

// SocialAccount 方言没有状态
func (d *Dialect) SocialAccount() database.SocialAccountDialect { return socialAccountDialect{} }

func (socialAccountDialect) SelectIdentity(issuer, subject string) (string, []any) {
	return `SELECT id, user_id, issuer, subject, email, created_at FROM user_identities WHERE issuer = ? AND subject = ?`, []any{issuer, subject}
}

func (socialAccountDialect) ScanIdentity(row interface{ Scan(...any) error }) (*database.SocialIdentity, error) {
	i := &database.SocialIdentity{}
	var email sql.NullString
	var createdAt string
	if err := row.Scan(&i.ID, &i.UserID, &i.Issuer, &i.Subject, &email, &createdAt); err != nil {
		return nil, err
	}
	i.Email, i.CreatedAt = email.String, parseStamp(createdAt)
	return i, nil
}

func (socialAccountDialect) SelectByID(id int64) (string, []any) {
	return `SELECT id, internal_id, username, status, role, upstream, display_name, email, upstream_email_verified, avatar_url
		FROM users WHERE id = ? AND kind = ?`, []any{id, database.UserKindSocial}
}

func (socialAccountDialect) ScanUser(row interface{ Scan(...any) error }) (*database.SocialUser, error) {
	u := &database.SocialUser{}
	var internalID, username, upstream, displayName, email, avatarURL sql.NullString
	if err := row.Scan(&u.ID, &internalID, &username, &u.Status, &u.Role, &upstream, &displayName, &email, &u.EmailVerified, &avatarURL); err != nil {
		return nil, err
	}
	u.InternalID, u.Username, u.Upstream = internalID.String, username.String, upstream.String
	u.DisplayName, u.Email, u.AvatarURL = displayName.String, email.String, avatarURL.String
	return u, nil
}

// insertSocial 没有口令：password_hash 为空串，密码登录也看不见这一种账号
const insertSocial = `INSERT INTO users (kind, internal_id, username, password_hash, display_name, email, upstream, upstream_email_verified, avatar_url, role, status, last_attempt_at, created_at, updated_at)
	SELECT ?, ?, ?, '', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?`

func (socialAccountDialect) InsertUser(u *database.SocialUser, now time.Time) (string, []any) {
	return insertSocial, socialValues(u, u.Role, u.Status, nil, now)
}

func (socialAccountDialect) InsertWaiting(u *database.SocialUser, max int, now time.Time) (string, []any) {
	return insertSocial + ` WHERE (SELECT COUNT(*) FROM users WHERE ` + isApplicant + `) < ?`,
		append(socialValues(u, 0, database.UserStatusWaiting, &now, now), database.UserStatusWaiting, max)
}

func socialValues(u *database.SocialUser, role, status int, lastAttempt *time.Time, now time.Time) []any {
	stamp := utcStamp(now)
	return []any{database.UserKindSocial, nullString(u.InternalID), nullString(u.Username), u.DisplayName, nullString(u.Email), nullString(u.Upstream),
		boolToInt(u.EmailVerified), nullString(u.AvatarURL), role, status, nullableStamp(lastAttempt), stamp, stamp}
}

func (socialAccountDialect) InsertIdentity(i *database.SocialIdentity) (string, []any) {
	return `INSERT INTO user_identities (user_id, issuer, subject, email, created_at) VALUES (?, ?, ?, ?, ?)`,
		[]any{i.UserID, i.Issuer, i.Subject, nullString(i.Email), utcStamp(i.CreatedAt)}
}

func (socialAccountDialect) UpdateProfile(id int64, p database.SocialProfile, now time.Time) (string, []any) {
	return `UPDATE users SET display_name = ?, email = ?, upstream_email_verified = ?, avatar_url = ?, updated_at = ? WHERE id = ? AND kind = ?`,
		[]any{p.DisplayName, nullString(p.Email), boolToInt(p.EmailVerified), nullString(p.AvatarURL), utcStamp(now), id, database.UserKindSocial}
}

func (socialAccountDialect) RecordSignIn(id int64, upstream, ip string, now time.Time) (string, []any) {
	return `UPDATE users SET last_login_at = ?, last_login_ip = ?, upstream = ? WHERE id = ? AND kind = ?`,
		[]any{utcStamp(now), ip, nullString(upstream), id, database.UserKindSocial}
}

func (socialAccountDialect) CountByInternalID(internalID string) (string, []any) {
	return `SELECT COUNT(*) FROM users WHERE internal_id = ?`, []any{internalID}
}

func (socialAccountDialect) CountByUsername(username string) (string, []any) {
	return `SELECT COUNT(*) FROM users WHERE username = ?`, []any{username}
}

func (socialAccountDialect) CountByIssuer(issuer string) (string, []any) {
	return `SELECT COUNT(*) FROM user_identities WHERE issuer = ?`, []any{issuer}
}

func (socialAccountDialect) IsDuplicate(err error) bool { return violatesUnique(err) }

var _ database.SocialAccountDialect = socialAccountDialect{}
