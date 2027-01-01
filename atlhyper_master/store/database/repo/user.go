// atlhyper_master_v2/database/repo/user.go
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
	open    database.OpenUpstreams
}

func newUserRepo(db *sql.DB, dialect database.UserDialect, open database.OpenUpstreams) *userRepo {
	return &userRepo{db: db, dialect: dialect, open: open}
}

func (r *userRepo) ChangeRole(ctx context.Context, id int64, role int) error {
	query, args := r.dialect.ChangeRole(id, role, r.open)
	return r.guarded(ctx, r.db, id, query, args)
}

func (r *userRepo) ChangeStatus(ctx context.Context, id int64, status int) error {
	query, args := r.dialect.ChangeStatus(id, status, r.open)
	return r.guarded(ctx, r.db, id, query, args)
}

// guarded 执行一条带「至少留一个进得来的管理员」条件的写；一行都没改时说明是哪一种
func (r *userRepo) guarded(ctx context.Context, on database.Queryer, id int64, query string, args []any) error {
	n, err := affected(on.ExecContext(ctx, query, args...))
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
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() // 提交后为空操作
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
	return tx.Commit()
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
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var users []*database.User
	for rows.Next() {
		user, err := r.dialect.ScanRow(rows)
		if err != nil {
			return nil, err
		}
		users = append(users, user)
	}
	return users, rows.Err()
}

func (r *userRepo) UsableAdmins(ctx context.Context) ([]int64, error) {
	query, args := r.dialect.SelectUsableAdmins(r.open)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (r *userRepo) HasAdmin(ctx context.Context) (bool, error) {
	query, args := r.dialect.CountAdmins()
	var n int
	err := r.db.QueryRowContext(ctx, query, args...).Scan(&n)
	return n > 0, err
}

func (r *userRepo) LockedOutExternals(ctx context.Context) (map[int64]database.ExternalLockout, error) {
	query, args := r.dialect.SelectLockedOutExternals(r.open)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]database.ExternalLockout{}
	for rows.Next() {
		var id int64
		var why database.ExternalLockout
		if err := rows.Scan(&id, &why); err != nil {
			return nil, err
		}
		out[id] = why
	}
	return out, rows.Err()
}

func (r *userRepo) queryOne(ctx context.Context, on database.Queryer, query string, args ...any) (*database.User, error) {
	rows, err := on.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	if !rows.Next() {
		return nil, rows.Err() // 没有行是 nil, nil；读取出错要报出来
	}
	return r.dialect.ScanRow(rows)
}
