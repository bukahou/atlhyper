// atlhyper_master_v2/database/sqlite/user_identity.go
// SQLite UserIdentityDialect 实现
package sqlite

import "AtlHyper/atlhyper_master/store/database"

type userIdentityDialect struct{}

func (d *userIdentityDialect) SelectUserID(issuer, subject string) (string, []any) {
	return `SELECT user_id FROM user_identities WHERE issuer = ? AND subject = ?`, []any{issuer, subject}
}

var _ database.UserIdentityDialect = (*userIdentityDialect)(nil)
