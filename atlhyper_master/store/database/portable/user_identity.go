// UserIdentityDialect 里写法通用的语句
package portable

import "AtlHyper/atlhyper_master/store/database"

type userIdentityDialect struct{}

func (d *userIdentityDialect) SelectUserID(issuer, subject string) (string, []any) {
	return `SELECT user_id FROM user_identities WHERE issuer = ? AND subject = ?`, []any{issuer, subject}
}

var _ database.UserIdentityDialect = (*userIdentityDialect)(nil)
