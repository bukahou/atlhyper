// atlhyper_master_v2/database/sqlite/auth_session.go
// SQLite AuthSessionDialect 实现（网页登录的会话与刷新令牌）
package sqlite

import (
	"database/sql"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type authSessionDialect struct{}

// AuthSession 方言没有状态
func (d *Dialect) AuthSession() database.AuthSessionDialect { return &authSessionDialect{} }

const authSessionColumns = `id, user_id, method, authenticated_at, upstream, created_at, last_used_at, idle_expires_at, expires_at, revoked_at, revoke_reason`

// prefixed 给逗号分隔的列名逐个加表别名
func prefixed(alias, columns string) string {
	parts := strings.Split(columns, ",")
	for i, p := range parts {
		parts[i] = alias + "." + strings.TrimSpace(p)
	}
	return strings.Join(parts, ", ")
}

func (d *authSessionDialect) InsertSession(s *database.AuthSession) (string, []any) {
	return `INSERT INTO auth_sessions (` + authSessionColumns + `) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, '')`,
		[]any{s.ID, s.UserID, s.Method, nullableStamp(s.AuthenticatedAt), nullString(s.Upstream), utcStamp(s.CreatedAt), utcStamp(s.LastUsedAt), utcStamp(s.IdleExpiresAt), utcStamp(s.ExpiresAt)}
}

func (d *authSessionDialect) InsertToken(t database.AuthRefreshToken) (string, []any) {
	return `INSERT INTO auth_refresh_tokens (token_hash, session_id, parent_hash, issued_at, used_at) VALUES (?, ?, ?, ?, NULL)`,
		[]any{t.Hash, t.SessionID, t.ParentHash, utcStamp(t.IssuedAt)}
}

func (d *authSessionDialect) MarkTokenUsed(tokenHash string, at time.Time) (string, []any) {
	return `UPDATE auth_refresh_tokens SET used_at = ? WHERE token_hash = ? AND used_at IS NULL`, []any{utcStamp(at), tokenHash}
}

func (d *authSessionDialect) SelectTokenUse(tokenHash string) (string, []any) {
	return `SELECT t.token_hash, t.session_id, t.parent_hash, t.issued_at, t.used_at, ` + prefixed("s", authSessionColumns) + `, ` + prefixed("u", userColumns) + `
		FROM auth_refresh_tokens t
		JOIN auth_sessions s ON s.id = t.session_id
		JOIN users u ON u.id = s.user_id
		WHERE t.token_hash = ?`, []any{tokenHash}
}

func (d *authSessionDialect) ScanTokenUse(row interface{ Scan(...any) error }) (*database.RefreshTokenUse, error) {
	var tok database.AuthRefreshToken
	var issuedAt string
	var usedAt sql.NullString
	sess, raw := sessionScanTargets()
	user, err := scanUser(row, append([]any{&tok.Hash, &tok.SessionID, &tok.ParentHash, &issuedAt, &usedAt}, raw.dest()...)...)
	if err != nil {
		return nil, err
	}
	tok.IssuedAt = parseStamp(issuedAt)
	tok.UsedAt = parseNullableStamp(usedAt)
	raw.fill(sess)
	return &database.RefreshTokenUse{Token: tok, Session: *sess, User: user}, nil
}

func (d *authSessionDialect) TouchSession(sessionID string, at, idleExpiresAt time.Time) (string, []any) {
	return `UPDATE auth_sessions SET last_used_at = ?, idle_expires_at = ? WHERE id = ?`, []any{utcStamp(at), utcStamp(idleExpiresAt), sessionID}
}

func (d *authSessionDialect) RevokeSession(sessionID string, at time.Time, reason string) (string, []any) {
	return `UPDATE auth_sessions SET revoked_at = ?, revoke_reason = ? WHERE id = ? AND revoked_at IS NULL`, []any{utcStamp(at), reason, sessionID}
}

func (d *authSessionDialect) SelectSessionWithUser(sessionID string) (string, []any) {
	return `SELECT ` + prefixed("s", authSessionColumns) + `, ` + prefixed("u", userColumns) + `
		FROM auth_sessions s JOIN users u ON u.id = s.user_id
		WHERE s.id = ?`, []any{sessionID}
}

func (d *authSessionDialect) ScanSessionWithUser(row interface{ Scan(...any) error }) (*database.AuthSession, *database.User, error) {
	sess, raw := sessionScanTargets()
	user, err := scanUser(row, raw.dest()...)
	if err != nil {
		return nil, nil, err
	}
	raw.fill(sess)
	return sess, user, nil
}

func (d *authSessionDialect) SelectSessionByTokenHash(tokenHash string) (string, []any) {
	return `SELECT ` + prefixed("s", authSessionColumns) + `
		FROM auth_sessions s JOIN auth_refresh_tokens t ON t.session_id = s.id
		WHERE t.token_hash = ?`, []any{tokenHash}
}

func (d *authSessionDialect) ScanSession(row interface{ Scan(...any) error }) (*database.AuthSession, error) {
	sess, raw := sessionScanTargets()
	if err := row.Scan(raw.dest()...); err != nil {
		return nil, err
	}
	raw.fill(sess)
	return sess, nil
}

func (d *authSessionDialect) RevokeUser(userID int64, at time.Time, reason string) (string, []any) {
	return `UPDATE auth_sessions SET revoked_at = ?, revoke_reason = ? WHERE user_id = ? AND revoked_at IS NULL`, []any{utcStamp(at), reason, userID}
}

func (d *authSessionDialect) RevokeSessionOf(userID int64, sessionID string, at time.Time, reason string) (string, []any) {
	return `UPDATE auth_sessions SET revoked_at = ?, revoke_reason = ? WHERE id = ? AND user_id = ? AND revoked_at IS NULL`, []any{utcStamp(at), reason, sessionID, userID}
}

func (d *authSessionDialect) RevokeOthers(userID int64, keepID string, at time.Time, reason string) (string, []any) {
	return `UPDATE auth_sessions SET revoked_at = ?, revoke_reason = ? WHERE user_id = ? AND id <> ? AND revoked_at IS NULL`, []any{utcStamp(at), reason, userID, keepID}
}

func (d *authSessionDialect) RevokeCreatedBefore(before, at time.Time, reason string) (string, []any) {
	return `UPDATE auth_sessions SET revoked_at = ?, revoke_reason = ? WHERE created_at < ? AND revoked_at IS NULL`, []any{utcStamp(at), reason, utcStamp(before)}
}

// DeleteEndedBefore 结束 = 作废，或闲置界限、最长界限过了；按其中最早的那个时刻算
func (d *authSessionDialect) DeleteEndedBefore(before time.Time) (string, []any) {
	b := utcStamp(before)
	return `DELETE FROM auth_sessions WHERE (revoked_at IS NOT NULL AND revoked_at < ?) OR idle_expires_at < ? OR expires_at < ?`, []any{b, b, b}
}

// sessionColumnsRaw 扫描会话各列用的中间变量（时间列是字符串）
type sessionColumnsRaw struct {
	id, method, createdAt, lastUsedAt, idleExpiresAt, expiresAt, reason string
	userID                                                              int64
	revokedAt, authenticatedAt, upstream                                sql.NullString
}

func sessionScanTargets() (*database.AuthSession, *sessionColumnsRaw) {
	return &database.AuthSession{}, &sessionColumnsRaw{}
}

// dest 与 authSessionColumns 同序
func (r *sessionColumnsRaw) dest() []any {
	return []any{&r.id, &r.userID, &r.method, &r.authenticatedAt, &r.upstream, &r.createdAt, &r.lastUsedAt, &r.idleExpiresAt, &r.expiresAt, &r.revokedAt, &r.reason}
}

func (r *sessionColumnsRaw) fill(s *database.AuthSession) {
	s.ID, s.UserID, s.Method = r.id, r.userID, r.method
	s.AuthenticatedAt, s.Upstream = parseNullableStamp(r.authenticatedAt), r.upstream.String
	s.CreatedAt, s.LastUsedAt = parseStamp(r.createdAt), parseStamp(r.lastUsedAt)
	s.IdleExpiresAt, s.ExpiresAt = parseStamp(r.idleExpiresAt), parseStamp(r.expiresAt)
	s.RevokedAt, s.RevokeReason = parseNullableStamp(r.revokedAt), r.reason
}

var _ database.AuthSessionDialect = (*authSessionDialect)(nil)
