// MySQL UserDialect 实现
//
// 修改、删除、列表作用于人的两种（本地、第三方）；按 id、按用户名读单个账号不分种类。
// 名单见 member.go，本地账号的登录见 local_account.go，第三方账号的见 social_account.go，服务账号的读写见 service_account.go。
package mysql

import (
	"encoding/json"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type userDialect struct{ portable.UserDialect }

// registeredAdmin 条件：a 这一行是启用着的管理员，用外部账号登录，或是设过口令的本地账号
var registeredAdmin = fmt.Sprintf(`a.role = %d AND a.status = %d AND (a.kind = '%s' OR (a.kind = '%s' AND EXISTS (
	SELECT 1 FROM idp_local_passwords p WHERE p.user_id = CAST(a.id AS CHAR) AND p.password_hash <> '')))`,
	database.UserRoleAdmin, database.UserStatusActive, database.UserKindSocial, database.UserKindLocal)

// providerOpen 条件：a 这个第三方账号用的那一家现在开着；要 openArgs 的两个参数
const providerOpen = `(? OR EXISTS (SELECT 1 FROM user_identities i WHERE i.user_id = a.id AND JSON_CONTAINS(CAST(? AS JSON), JSON_QUOTE(i.issuer))))`

// emailStillListed 条件：上游最近一次给 a 的邮箱还是名单上的那一个，再来登录时核对得过去（写法同 database.NormalizeEmail）
const emailStillListed = `lower(trim(COALESCE(a.upstream_email, ''))) = COALESCE(a.email, '')`

// usableAdmin 条件：a 这一行是进得来的管理员；要 openArgs 的两个参数。
// 还没注册的、用外部账号而现在进不来的不算：只剩他们时没有人进得来
var usableAdmin = registeredAdmin + ` AND (a.kind <> '` + database.UserKindSocial + `' OR (` + providerOpen + ` AND ` + emailStillListed + `))`

// openArgs 现在开着哪几家，providerOpen 的两个参数
func openArgs(open database.OpenUpstreams) []any {
	issuers, _ := json.Marshal(append([]string{}, open.Issuers...)) // 一串字符串，不会失败
	return []any{portable.BoolToInt(!open.Known), string(issuers)}
}

// otherUsers 改 users 的语句里再查 users：MySQL 不让直接查正在改的那张表，先取成一张临时的（DISTINCT 让它不被并回外层）
const otherUsers = `(SELECT DISTINCT id, role, status, kind, email, upstream_email FROM users)`

// keepsAnAdmin 条件：这一行本来就不是启用中的管理员，或者另外还有进得来的管理员；要 openArgs 的两个参数
var keepsAnAdmin = fmt.Sprintf(`(NOT (role = %d AND status = %d) OR EXISTS (SELECT 1 FROM `+otherUsers+` a WHERE a.id <> users.id AND %s))`,
	database.UserRoleAdmin, database.UserStatusActive, usableAdmin)

// ChangeRole 改完仍是管理员的不用看还剩几个
func (d *userDialect) ChangeRole(id int64, role int, open database.OpenUpstreams) (string, []any) {
	return `UPDATE users SET role = ?, updated_at = ? WHERE id = ? AND ` + portable.IsPerson + ` AND (? = ? OR ` + keepsAnAdmin + `)`,
		append([]any{role, portable.UTCStamp(time.Now()), id, role, database.UserRoleAdmin}, openArgs(open)...)
}

func (d *userDialect) ChangeStatus(id int64, status int, open database.OpenUpstreams) (string, []any) {
	return `UPDATE users SET status = ?, updated_at = ? WHERE id = ? AND ` + portable.IsPerson + ` AND (? = ? OR ` + keepsAnAdmin + `)`,
		append([]any{status, portable.UTCStamp(time.Now()), id, status, database.UserStatusActive}, openArgs(open)...)
}

func (d *userDialect) SelectUsableAdmins(open database.OpenUpstreams) (string, []any) {
	return "SELECT a.id FROM users a WHERE " + usableAdmin + " ORDER BY a.id", openArgs(open)
}

func (d *userDialect) CountAdmins() (string, []any) {
	return "SELECT COUNT(*) FROM users a WHERE " + registeredAdmin, nil
}

func (d *userDialect) SelectLockedOutExternals(open database.OpenUpstreams) (string, []any) {
	return `SELECT id, why FROM (SELECT a.id, CASE WHEN NOT ` + providerOpen + ` THEN ? WHEN NOT ` + emailStillListed + ` THEN ? END AS why
		FROM users a WHERE a.kind = ?) l WHERE why IS NOT NULL`,
		append(openArgs(open), string(database.LockoutProviderRemoved), string(database.LockoutEmailChanged), database.UserKindSocial)
}

var _ database.UserDialect = (*userDialect)(nil)
