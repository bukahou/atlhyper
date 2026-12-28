// atlhyper_master_v2/database/repo/user.go
// UserRepository 实现
package repo

import (
	"context"
	"database/sql"

	"AtlHyper/atlhyper_master_v2/database"
)

type userRepo struct {
	db      *sql.DB
	dialect database.UserDialect
}

func newUserRepo(db *sql.DB, dialect database.UserDialect) *userRepo {
	return &userRepo{db: db, dialect: dialect}
}

// Create 建本地账号：方言一律写 kind = local
func (r *userRepo) Create(ctx context.Context, user *database.User) error {
	query, args := r.dialect.Insert(user)
	result, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	id, _ := result.LastInsertId()
	user.ID = id
	user.Kind = database.UserKindLocal
	return nil
}

func (r *userRepo) Update(ctx context.Context, user *database.User) error {
	query, args := r.dialect.Update(user)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

// Delete 外部身份与账号同一个事务里删：只删掉一边的话，这个人再登录时要么撞唯一约束，要么指向不存在的账号
func (r *userRepo) Delete(ctx context.Context, id int64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() // 提交后为空操作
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
	return r.queryOne(ctx, query, args...)
}

func (r *userRepo) GetByUsername(ctx context.Context, username string) (*database.User, error) {
	query, args := r.dialect.SelectByUsername(username)
	return r.queryOne(ctx, query, args...)
}

func (r *userRepo) GetByUsernameForPasswordLogin(ctx context.Context, username string) (*database.User, error) {
	query, args := r.dialect.SelectByUsernameForPasswordLogin(username)
	return r.queryOne(ctx, query, args...)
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

func (r *userRepo) UpdateLastLogin(ctx context.Context, id int64, ip string) error {
	query, args := r.dialect.UpdateLastLogin(id, ip)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

func (r *userRepo) queryOne(ctx context.Context, query string, args ...any) (*database.User, error) {
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	if !rows.Next() {
		return nil, rows.Err() // 没有行是 nil, nil；读取出错要报出来
	}
	return r.dialect.ScanRow(rows)
}
