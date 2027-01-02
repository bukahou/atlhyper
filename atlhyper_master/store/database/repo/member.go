// MemberRepository 实现（成员名单）
package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type memberRepo struct {
	db         *sql.DB
	dialect    database.MemberDialect
	identities database.SocialAccountDialect
	sessions   database.AuthSessionDialect
	turns      database.WriteTurnDialect
	open       database.OpenUpstreams
}

func newMemberRepo(db *sql.DB, dialect database.Dialect, open database.OpenUpstreams) *memberRepo {
	return &memberRepo{db: db, dialect: dialect.Member(), identities: dialect.SocialAccount(), sessions: dialect.AuthSession(), turns: dialect.WriteTurn(), open: open}
}

func (r *memberRepo) InTx(ctx context.Context, do func(on database.Queryer) error) error {
	return inTransaction(ctx, r.db, func(tx *sql.Tx) error {
		if err := do(tx); err != nil {
			return err
		}
		return nil
	})
}

func (r *memberRepo) FindByEmail(ctx context.Context, on database.Queryer, email string) (*database.User, error) {
	query, args := r.dialect.SelectByEmail(email)
	return r.one(ctx, on, query, args)
}

func (r *memberRepo) one(ctx context.Context, on database.Queryer, query string, args []any) (*database.User, error) {
	user, err := r.dialect.ScanMember(on.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return user, err
}

func (r *memberRepo) Add(ctx context.Context, on database.Queryer, m database.NewMember) (int64, error) {
	return r.dialect.Insert(ctx, on, m, time.Now())
}

func (r *memberRepo) ClaimExternal(ctx context.Context, on database.Queryer, email string, user *database.SocialUser, identity *database.SocialIdentity) (bool, error) {
	now := time.Now().UTC().Truncate(time.Second) // 与存进库的同一精度
	id, err := r.dialect.ClaimExternal(ctx, on, email, user, now)
	switch {
	case err != nil && r.dialect.IsDuplicate(err): // 这条语句写的唯一的一列就是稳定键
		return false, fmt.Errorf("%w: %w", database.ErrInternalIDTaken, err)
	case err != nil:
		return false, fmt.Errorf("占住名单里的一行: %w", err)
	case id == 0:
		return false, nil
	}
	claimed := *identity
	claimed.UserID, claimed.CreatedAt = id, now
	query, args := r.identities.InsertIdentity(&claimed)
	claimed.ID, err = insertedID(on.ExecContext(ctx, query, args...))
	switch {
	case err != nil && r.dialect.IsDuplicate(err):
		return false, fmt.Errorf("%w: %w", database.ErrIdentityExists, err)
	case err != nil:
		return false, fmt.Errorf("记外部身份: %w", err)
	}
	user.ID, *identity = id, claimed
	return true, nil
}

func (r *memberRepo) ClaimLocal(ctx context.Context, on database.Queryer, id int64, email string) (bool, error) {
	query, args := r.dialect.ClaimLocal(id, email, time.Now())
	n, err := execAffected(ctx, on, query, args...)
	return n > 0, err
}

func (r *memberRepo) Absorb(ctx context.Context, on database.Queryer, id int64, email string) (*database.User, error) {
	if err := takeTurn(ctx, on, r.turns, turnAdmins); err != nil { // 搬过去的角色比他现在的低时，要看另外还有没有管理员
		return nil, err
	}
	taken, err := r.dialect.TakeUnregistered(ctx, on, email)
	if err != nil || taken == nil {
		return nil, err
	}
	query, args := r.dialect.DeleteCodes(taken.ID)
	if _, err := on.ExecContext(ctx, query, args...); err != nil {
		return nil, fmt.Errorf("删那一行没用掉的码: %w", err)
	}
	query, args = r.dialect.AdoptRow(id, taken, r.open, time.Now())
	n, err := execAffected(ctx, on, query, args...)
	switch {
	case err != nil:
		return nil, fmt.Errorf("把名单里的一行搬到他的账号上: %w", err)
	case n == 0: // 他的账号这期间没了：那一行要留着，由调用方把事务退回
		return nil, database.ErrUserNotFound
	}
	return taken, nil
}

func (r *memberRepo) ResetSignIn(ctx context.Context, on database.Queryer, id int64, email string) error {
	now := time.Now()
	query, args := r.dialect.ResetSignIn(id, email, now)
	n, err := execAffected(ctx, on, query, args...)
	switch {
	case err != nil && r.dialect.IsDuplicate(err):
		return fmt.Errorf("%w: %w", database.ErrEmailTaken, err)
	case err != nil:
		return err
	case n == 0:
		return r.whyNotReset(ctx, on, id)
	}
	return r.clearSignIn(ctx, on, id, now)
}

// clearSignIn 外部身份、口令、没用掉的码删掉，网页登录全部作废
func (r *memberRepo) clearSignIn(ctx context.Context, on database.Queryer, id int64, now time.Time) error {
	revoke := func(id int64) (string, []any) {
		return r.sessions.RevokeUser(id, now, database.SessionRevokeSignInReset)
	}
	for _, statement := range []func(int64) (string, []any){r.dialect.DeleteIdentities, r.dialect.DeletePassword, r.dialect.DeleteCodes, revoke} {
		query, args := statement(id)
		if _, err := on.ExecContext(ctx, query, args...); err != nil {
			return fmt.Errorf("清掉他的登录方式: %w", err)
		}
	}
	return nil
}

func (r *memberRepo) SwitchToLocal(ctx context.Context, on database.Queryer, id int64) error {
	now := time.Now()
	query, args := r.dialect.SwitchToLocal(id, now)
	n, err := execAffected(ctx, on, query, args...)
	switch {
	case err != nil:
		return fmt.Errorf("改成本地账号: %w", err)
	case n == 0:
		return database.ErrUserNotFound
	}
	return r.clearSignIn(ctx, on, id, now)
}

// whyNotReset 一行都没改：没有这个人，或他是管理员
func (r *memberRepo) whyNotReset(ctx context.Context, on database.Queryer, id int64) error {
	query, args := r.dialect.SelectByID(id)
	user, err := r.one(ctx, on, query, args)
	switch {
	case err != nil:
		return err
	case user == nil:
		return database.ErrUserNotFound
	}
	return database.ErrMemberIsAdmin
}

var _ database.MemberRepository = (*memberRepo)(nil)
