// APITokenDialect 里写法通用的语句（访问令牌：只存哈希与显示用前缀）
package portable

import (
	"database/sql"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type APITokenDialect struct{}

const apiTokenColumns = "id, user_id, name, token_hash, token_prefix, expires_at, last_used_at, created_by, created_at, revoked_at"

func (d *APITokenDialect) SelectByHash(tokenHash string) (string, []any) {
	return "SELECT " + apiTokenColumns + " FROM api_tokens WHERE token_hash = ?", []any{tokenHash}
}

func (d *APITokenDialect) SelectAll() (string, []any) {
	return "SELECT " + apiTokenColumns + " FROM api_tokens ORDER BY user_id, id DESC", nil
}

func (d *APITokenDialect) SelectByUser(userID int64) (string, []any) {
	return "SELECT " + apiTokenColumns + " FROM api_tokens WHERE user_id = ? ORDER BY id DESC", []any{userID}
}

// Revoke 已吊销的保持第一次的时间；命中的行数为 0 说明该账号下没有这枚令牌
func (d *APITokenDialect) Revoke(userID, tokenID int64, at time.Time) (string, []any) {
	return `UPDATE api_tokens SET revoked_at = COALESCE(revoked_at, ?) WHERE id = ? AND user_id = ?`,
		[]any{UTCStamp(at), tokenID, userID}
}

func (d *APITokenDialect) Touch(id int64, usedAt time.Time) (string, []any) {
	return `UPDATE api_tokens SET last_used_at = ? WHERE id = ?`, []any{UTCStamp(usedAt), id}
}

func (d *APITokenDialect) ScanRow(rows *sql.Rows) (*database.APIToken, error) {
	token := &database.APIToken{}
	var expiresAt, lastUsedAt, revokedAt sql.NullString
	var createdAt string
	err := rows.Scan(&token.ID, &token.UserID, &token.Name, &token.TokenHash, &token.TokenPrefix,
		&expiresAt, &lastUsedAt, &token.CreatedBy, &createdAt, &revokedAt)
	if err != nil {
		return nil, err
	}
	if token.ExpiresAt, err = parseValidityStamp(expiresAt, "expires_at"); err != nil {
		return nil, err
	}
	if token.RevokedAt, err = parseValidityStamp(revokedAt, "revoked_at"); err != nil {
		return nil, err
	}
	token.LastUsedAt = ParseNullableStamp(lastUsedAt)
	token.CreatedAt = ParseStamp(createdAt)
	return token, nil
}

// parseValidityStamp 到期与吊销时间决定令牌是否有效：存了却解析不了按读取失败处理，
// ⛔ 不当成「没有」（那会把一枚该失效的令牌当成永不过期、未吊销）
func parseValidityStamp(column sql.NullString, name string) (*time.Time, error) {
	if !column.Valid {
		return nil, nil
	}
	at, err := time.Parse(time.RFC3339, column.String)
	if err != nil {
		return nil, fmt.Errorf("api_tokens.%s 不是 RFC 3339 时间: %w", name, err)
	}
	return &at, nil
}
