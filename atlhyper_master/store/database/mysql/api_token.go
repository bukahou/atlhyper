// MySQL APITokenDialect 实现（访问令牌：只存哈希与显示用前缀）
package mysql

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type apiTokenDialect struct{ portable.APITokenDialect }

// InsertWithinLimit 计数与写入在同一条语句里：数过的那一段上着锁，并发签发时后一个等前一个提交，或撞成死锁被退回
func (d *apiTokenDialect) InsertWithinLimit(token *database.APIToken, limit int) (string, []any) {
	return `INSERT INTO api_tokens (user_id, name, token_hash, token_prefix, expires_at, created_by, created_at)
	SELECT ?, ?, ?, ?, ?, ?, ? FROM DUAL
	WHERE (SELECT COUNT(*) FROM api_tokens WHERE user_id = ? AND revoked_at IS NULL) < ?`,
		[]any{token.UserID, token.Name, token.TokenHash, token.TokenPrefix, portable.NullableStamp(token.ExpiresAt),
			token.CreatedBy, portable.UTCStamp(token.CreatedAt), token.UserID, limit}
}

// IsUnknownAccount 令牌的 user_id 指向的账号不存在
func (d *apiTokenDialect) IsUnknownAccount(err error) bool {
	return violatesForeignKey(err)
}

var _ database.APITokenDialect = (*apiTokenDialect)(nil)
