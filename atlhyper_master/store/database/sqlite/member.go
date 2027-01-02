// SQLite MemberDialect 实现：成员名单（users 里的人，表结构见 00114），另写身份内核的口令表与码表（00110）
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type memberDialect struct{ portable.MemberDialect }

// Member 方言没有状态
func (d *Dialect) Member() database.MemberDialect { return memberDialect{} }

// unregistered 条件：还没注册的一行，而且进得来。口令另查一次：设口令与记注册时间是先后两条写，中间断了的不能让别人占走
const unregistered = portable.IsLocal + ` AND registered_at IS NULL AND status = 1
	AND NOT EXISTS (SELECT 1 FROM idp_local_passwords p WHERE p.user_id = CAST(users.id AS TEXT) AND p.password_hash <> '')`

// Insert 只有唯一约束撞了才跳过，别的约束照样报错
func (memberDialect) Insert(ctx context.Context, on database.Queryer, m database.NewMember, now time.Time) (int64, error) {
	stamp := portable.UTCStamp(now)
	return returnedID(on.QueryRowContext(ctx, `INSERT INTO users (kind, password_hash, email, role, status, added_by_id, added_by, created_at, updated_at)
		VALUES (?, '', ?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING RETURNING id`,
		database.UserKindLocal, portable.NullString(database.NormalizeEmail(m.Email)), m.Role, database.UserStatusActive, m.AddedByID, m.AddedBy, stamp, stamp))
}

// returnedID 带 RETURNING id 的一条写：一行都没写返回 0
func returnedID(row *sql.Row) (id int64, err error) {
	if err = row.Scan(&id); errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

// ClaimExternal 名字按上游给的；原来有账号名的留着
func (memberDialect) ClaimExternal(ctx context.Context, on database.Queryer, email string, u *database.SocialUser, now time.Time) (int64, error) {
	stamp := portable.UTCStamp(now)
	return returnedID(on.QueryRowContext(ctx, `UPDATE users SET kind = ?, internal_id = ?, upstream = ?, display_name = ?, upstream_email = ?, upstream_email_verified = ?, avatar_url = ?,
			email_verified = 0, registered_at = ?, updated_at = ?
		WHERE email = ? AND `+unregistered+` RETURNING id`,
		database.UserKindSocial, portable.NullString(u.InternalID), portable.NullString(u.Upstream), u.DisplayName, portable.NullString(u.Email), portable.BoolToInt(u.EmailVerified), portable.NullString(u.AvatarURL),
		stamp, stamp, database.NormalizeEmail(email)))
}

func (d memberDialect) TakeUnregistered(ctx context.Context, on database.Queryer, email string) (*database.User, error) {
	taken, err := d.ScanMember(on.QueryRowContext(ctx, `DELETE FROM users WHERE email = ? AND `+unregistered+` RETURNING `+portable.UserColumns, database.NormalizeEmail(email)))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return taken, err
}

func (memberDialect) AdoptRow(id int64, from *database.User, open database.OpenUpstreams, now time.Time) (string, []any) {
	upstreams := openArgs(open)
	return `UPDATE users SET email = ?, added_by_id = ?, added_by = ?, updated_at = ?,
			role = CASE WHEN ? = ? OR ` + keepsAnAdmin + ` THEN ? ELSE role END
		WHERE id = ? AND kind = ?`,
		[]any{from.Email, nullID(from.AddedByID), portable.NullString(from.AddedBy), portable.UTCStamp(now), from.Role, database.UserRoleAdmin, upstreams[0], upstreams[1], from.Role, id, database.UserKindSocial}
}

// SwitchToLocal 没有邮箱也没有账号名的（上游没给过邮箱）给他起一个「user-编号」：改成用口令登录之后总要有一个登录名
func (memberDialect) SwitchToLocal(id int64, now time.Time) (string, []any) {
	return `UPDATE users SET kind = ?, username = COALESCE(username, CASE WHEN email IS NULL THEN 'user-' || id END), email_verified = 0, internal_id = NULL, upstream = NULL, upstream_email = NULL, upstream_email_verified = 0, avatar_url = NULL, updated_at = ?
		WHERE id = ? AND kind = ?`, []any{database.UserKindLocal, portable.UTCStamp(now), id, database.UserKindSocial}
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
