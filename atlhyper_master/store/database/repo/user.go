// UserRepository 实现
package repo

import (
	"context"
	"database/sql"

	"AtlHyper/atlhyper_master/store/database"
)

type userRepo struct {
	db      *sql.DB
	dialect database.UserDialect
	turns   database.WriteTurnDialect
	open    database.OpenUpstreams
}

func newUserRepo(db *sql.DB, dialect database.UserDialect, turns database.WriteTurnDialect, open database.OpenUpstreams) *userRepo {
	return &userRepo{db: db, dialect: dialect, turns: turns, open: open}
}

func (r *userRepo) ChangeRole(ctx context.Context, id int64, role int) error {
	query, args := r.dialect.ChangeRole(id, role, r.open)
	return r.guardedAlone(ctx, id, query, args)
}

func (r *userRepo) ChangeStatus(ctx context.Context, id int64, status int) error {
	query, args := r.dialect.ChangeStatus(id, status, r.open)
	return r.guardedAlone(ctx, id, query, args)
}

// guardedAlone 两个管理员同时互相降级时，后一个要看到前一个已经降了
func (r *userRepo) guardedAlone(ctx context.Context, id int64, query string, args []any) error {
	return oneAtATime(ctx, r.db, r.turns, turnAdmins, func(tx *sql.Tx) error { return r.guarded(ctx, tx, id, query, args) })
}

// guarded 执行一条带「至少留一个进得来的管理员」条件的写；一行都没改时说明是哪一种
func (r *userRepo) guarded(ctx context.Context, on database.Queryer, id int64, query string, args []any) error {
	n, err := execAffected(ctx, on, query, args...)
	if err != nil || n > 0 {
		return err
	}
	query, args = r.dialect.SelectByID(id)
	user, err := r.queryOne(ctx, on, query, args...)
	switch {
	case err != nil:
		return err
	case user == nil || !user.IsPerson():
		return database.ErrUserNotFound
	}
	return database.ErrLastActiveAdmin
}

// Delete 先停用（带着同一个条件，也先拿到写锁），再在同一个事务里删外部身份与账号：只删掉一边的话，
// 这个人再登录时要么撞唯一约束，要么指向不存在的账号
func (r *userRepo) Delete(ctx context.Context, id int64) error {
	return oneAtATime(ctx, r.db, r.turns, turnAdmins, func(tx *sql.Tx) error {
		query, args := r.dialect.ChangeStatus(id, database.UserStatusDisabled, r.open)
		if err := r.guarded(ctx, tx, id, query, args); err != nil {
			return err
		}
		for _, statement := range []func(int64) (string, []any){r.dialect.DeleteIdentities, r.dialect.Delete} {
			query, args := statement(id)
			if _, err := tx.ExecContext(ctx, query, args...); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *userRepo) GetByID(ctx context.Context, id int64) (*database.User, error) {
	query, args := r.dialect.SelectByID(id)
	return r.queryOne(ctx, r.db, query, args...)
}

func (r *userRepo) GetByUsername(ctx context.Context, username string) (*database.User, error) {
	query, args := r.dialect.SelectByUsername(username)
	return r.queryOne(ctx, r.db, query, args...)
}

func (r *userRepo) ListPeople(ctx context.Context) ([]*database.User, error) {
	query, args := r.dialect.SelectPeople()
	return queryRowsOrNil(ctx, r.db, r.dialect.ScanRow, query, args...)
}

func (r *userRepo) UsableAdmins(ctx context.Context) ([]int64, error) {
	query, args := r.dialect.SelectUsableAdmins(r.open)
	return queryRowsOrNil(ctx, r.db, scanValue[int64], query, args...)
}

func (r *userRepo) HasAdmin(ctx context.Context) (bool, error) {
	query, args := r.dialect.CountAdmins()
	n, err := countRows[int](ctx, r.db, query, args...)
	return n > 0, err
}

func (r *userRepo) LockedOutExternals(ctx context.Context) (map[int64]database.ExternalLockout, error) {
	query, args := r.dialect.SelectLockedOutExternals(r.open)
	return queryMap(ctx, r.db, scanPair[int64, database.ExternalLockout], query, args...)
}

func (r *userRepo) queryOne(ctx context.Context, on database.Queryer, query string, args ...any) (*database.User, error) {
	return queryRowOrNil(ctx, on, r.dialect.ScanRow, query, args...)
}
