// MySQL MemberDialect 实现：成员名单（users 里的人），另写身份内核的口令表与码表
//
// MySQL 没有 RETURNING：写到的是哪一行，新写的向驱动要编号，改的用 LAST_INSERT_ID(id) 带回来，删的先读出来再删
package mysql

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

// unregisteredEmail 条件：这个邮箱的还没注册的一行，而且进得来。邮箱查 member_email（人的邮箱，有唯一键）：email 上没有键，会把整张表锁住。
// 口令另查一次：设口令与记注册时间是先后两条写，中间断了的不能让别人占走
const unregisteredEmail = `member_email = ? AND ` + portable.IsLocal + ` AND registered_at IS NULL AND status = 1
	AND NOT EXISTS (SELECT 1 FROM idp_local_passwords p WHERE p.user_id = CAST(users.id AS CHAR) AND p.password_hash <> '')`

// Insert 只有唯一约束撞了才跳过，别的约束照样报错；撞了的那一句自己退回，外面的事务不受影响
func (memberDialect) Insert(ctx context.Context, on database.Queryer, m database.NewMember, now time.Time) (int64, error) {
	stamp := portable.UTCStamp(now)
	id, err := writtenID(on.ExecContext(ctx, `INSERT INTO users (kind, password_hash, email, role, status, added_by_id, added_by, created_at, updated_at)
		VALUES (?, '', ?, ?, ?, ?, ?, ?, ?)`,
		database.UserKindLocal, portable.NullString(database.NormalizeEmail(m.Email)), m.Role, database.UserStatusActive, m.AddedByID, m.AddedBy, stamp, stamp))
	if violatesUnique(err) {
		return 0, nil
	}
	return id, err
}

// writtenID 写到的那一行的编号；一行都没写到返回 0
func writtenID(written sql.Result, err error) (int64, error) {
	if err != nil {
		return 0, err
	}
	if n, err := written.RowsAffected(); err != nil || n == 0 {
		return 0, err
	}
	return written.LastInsertId()
}

// ClaimExternal 名字按上游给的；原来有账号名的留着
func (memberDialect) ClaimExternal(ctx context.Context, on database.Queryer, email string, u *database.SocialUser, now time.Time) (int64, error) {
	stamp := portable.UTCStamp(now)
	return writtenID(on.ExecContext(ctx, `UPDATE users SET id = LAST_INSERT_ID(id), kind = ?, internal_id = ?, upstream = ?, display_name = ?, upstream_email = ?, upstream_email_verified = ?, avatar_url = ?,
			email_verified = 0, registered_at = ?, updated_at = ?
		WHERE `+unregisteredEmail,
		database.UserKindSocial, portable.NullString(u.InternalID), portable.NullString(u.Upstream), u.DisplayName, portable.NullString(u.Email), portable.BoolToInt(u.EmailVerified), portable.NullString(u.AvatarURL),
		stamp, stamp, database.NormalizeEmail(email)))
}

// TakeUnregistered 先锁住这个邮箱的一行再删：是不是还没注册由删的那一句判，它读口令表时读的是最新的，读出来到删掉之间这一行不会变
func (d memberDialect) TakeUnregistered(ctx context.Context, on database.Queryer, email string) (*database.User, error) {
	email = database.NormalizeEmail(email)
	taken, err := d.ScanMember(on.QueryRowContext(ctx, `SELECT `+portable.UserColumns+` FROM users WHERE member_email = ? FOR UPDATE`, email))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	deleted, err := on.ExecContext(ctx, `DELETE FROM users WHERE `+unregisteredEmail, email)
	if err != nil {
		return nil, err
	}
	if n, err := deleted.RowsAffected(); err != nil || n == 0 {
		return nil, err
	}
	return taken, nil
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
	return `UPDATE users SET kind = ?, username = COALESCE(username, CASE WHEN email IS NULL THEN CONCAT('user-', id) END), email_verified = 0, internal_id = NULL, upstream = NULL, upstream_email = NULL, upstream_email_verified = 0, avatar_url = NULL, updated_at = ?
		WHERE id = ? AND kind = ?`, []any{database.UserKindLocal, portable.UTCStamp(now), id, database.UserKindSocial}
}

func (memberDialect) DeletePassword(id int64) (string, []any) {
	return `DELETE FROM idp_local_passwords WHERE user_id = CAST(? AS CHAR)`, []any{id}
}

func (memberDialect) DeleteCodes(id int64) (string, []any) {
	return `DELETE FROM idp_local_codes WHERE subject = CAST(? AS CHAR)`, []any{id}
}

func (memberDialect) IsDuplicate(err error) bool { return violatesUnique(err) }

// nullID 编号 0 = 没有
func nullID(id int64) sql.NullInt64 { return sql.NullInt64{Int64: id, Valid: id != 0} }

var _ database.MemberDialect = memberDialect{}
