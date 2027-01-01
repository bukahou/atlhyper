// atlhyper_master_v2/database/sqlite/social_account.go
// SQLite SocialAccountDialect 实现：users 表里 kind = social 的行，与它们的外部身份
//
// 读写账号的语句都带 kind 条件：拿本地账号或服务账号的 id 调用等同于不存在。
package sqlite

import (
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master/store/database"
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
	return `SELECT id, internal_id, username, status, role, upstream, display_name, upstream_email, upstream_email_verified, avatar_url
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

func (socialAccountDialect) InsertIdentity(i *database.SocialIdentity) (string, []any) {
	return `INSERT INTO user_identities (user_id, issuer, subject, email, created_at) VALUES (?, ?, ?, ?, ?)`,
		[]any{i.UserID, i.Issuer, i.Subject, nullString(i.Email), utcStamp(i.CreatedAt)}
}

func (socialAccountDialect) UpdateProfile(id int64, p database.SocialProfile, now time.Time) (string, []any) {
	return `UPDATE users SET display_name = ?, upstream_email = ?, upstream_email_verified = ?, avatar_url = ?, updated_at = ? WHERE id = ? AND kind = ?`,
		[]any{p.DisplayName, nullString(p.Email), boolToInt(p.EmailVerified), nullString(p.AvatarURL), utcStamp(now), id, database.UserKindSocial}
}

func (socialAccountDialect) RecordSignIn(id int64, upstream, ip string, now time.Time) (string, []any) {
	return `UPDATE users SET last_login_at = ?, last_login_ip = ?, upstream = ? WHERE id = ? AND kind = ?`,
		[]any{utcStamp(now), ip, nullString(upstream), id, database.UserKindSocial}
}

func (socialAccountDialect) CountByUsername(username string) (string, []any) {
	return `SELECT COUNT(*) FROM users WHERE username = ?`, []any{username}
}

func (socialAccountDialect) CountByIssuer(issuer string) (string, []any) {
	return `SELECT COUNT(*) FROM user_identities WHERE issuer = ?`, []any{issuer}
}

var _ database.SocialAccountDialect = socialAccountDialect{}
