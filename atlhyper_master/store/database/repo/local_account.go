// atlhyper_master_v2/database/repo/local_account.go
// LocalAccountRepository 实现（users 表里 kind = local 的行；口令在身份内核的表里）
package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type localAccountRepo struct {
	db      *sql.DB
	dialect database.LocalAccountDialect
}

func newLocalAccountRepo(db *sql.DB, dialect database.LocalAccountDialect) *localAccountRepo {
	return &localAccountRepo{db: db, dialect: dialect}
}

func (r *localAccountRepo) one(ctx context.Context, query string, args []any) (*database.User, error) {
	user, err := r.dialect.ScanUser(r.db.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return user, err
}

func (r *localAccountRepo) GetByID(ctx context.Context, id int64) (*database.User, error) {
	query, args := r.dialect.SelectByID(id)
	return r.one(ctx, query, args)
}

func (r *localAccountRepo) GetByUsername(ctx context.Context, username string) (*database.User, error) {
	query, args := r.dialect.SelectByUsername(username)
	return r.one(ctx, query, args)
}

func (r *localAccountRepo) GetByVerifiedEmail(ctx context.Context, email string) (*database.User, error) {
	query, args := r.dialect.SelectByVerifiedEmail(email)
	return r.one(ctx, query, args)
}

func (r *localAccountRepo) UsernameTaken(ctx context.Context, username string) (bool, error) {
	query, args := r.dialect.CountByUsername(username)
	var n int
	err := r.db.QueryRowContext(ctx, query, args...).Scan(&n)
	return n > 0, err
}

func (r *localAccountRepo) Create(ctx context.Context, user *database.User) error {
	query, args := r.dialect.Insert(user, time.Now())
	id, err := insertedID(r.db.ExecContext(ctx, query, args...))
	if err != nil {
		return r.explainTaken(ctx, err, user.Username)
	}
	user.ID, user.Kind = id, database.UserKindLocal
	return nil
}

func (r *localAccountRepo) SetUsername(ctx context.Context, id int64, username string) error {
	query, args := r.dialect.SetUsername(id, username, time.Now())
	return r.mustChange(ctx, username, query, args)
}

func (r *localAccountRepo) SetEmail(ctx context.Context, id int64, email string, verified bool) error {
	query, args := r.dialect.SetEmail(id, email, verified, time.Now())
	return r.mustChange(ctx, "", query, args)
}

func (r *localAccountRepo) UseEmailToSignIn(ctx context.Context, id int64, email string) (bool, error) {
	query, args := r.dialect.UseEmailToSignIn(id, email, time.Now())
	n, err := affected(r.db.ExecContext(ctx, query, args...))
	return n > 0, err
}

func (r *localAccountRepo) AddEmail(ctx context.Context, id int64, email string) error {
	query, args := r.dialect.AddEmail(id, email, time.Now())
	return r.mustChange(ctx, "", query, args)
}

// SetDisplayName 查重与写在同一条语句里；一行都没改时再看是哪一种
func (r *localAccountRepo) SetDisplayName(ctx context.Context, id int64, name string) error {
	query, args := r.dialect.SetDisplayName(id, name, time.Now())
	n, err := affected(r.db.ExecContext(ctx, query, args...))
	if err != nil || n > 0 {
		return err
	}
	user, err := r.GetByID(ctx, id)
	switch {
	case err != nil:
		return err
	case user == nil:
		return database.ErrUserNotFound
	}
	return database.ErrNameTaken
}

func (r *localAccountRepo) mustChange(ctx context.Context, username, query string, args []any) error {
	n, err := affected(r.db.ExecContext(ctx, query, args...))
	switch {
	case err != nil:
		return r.explainTaken(ctx, err, username)
	case n == 0:
		return database.ErrUserNotFound
	}
	return nil
}

// explainTaken 撞了唯一约束时说明撞的是哪一样：约束的结果码不带是哪一列，回头查一次用户名（没写用户名的只会是邮箱）
func (r *localAccountRepo) explainTaken(ctx context.Context, cause error, username string) error {
	if !r.dialect.IsDuplicate(cause) {
		return cause
	}
	if username != "" {
		taken, err := r.UsernameTaken(ctx, username)
		if err != nil {
			return fmt.Errorf("%w（重查用户名也失败: %w）", cause, err)
		}
		if taken {
			return fmt.Errorf("%w: %w", database.ErrUsernameTaken, cause)
		}
	}
	return fmt.Errorf("%w: %w", database.ErrEmailTaken, cause)
}

func (r *localAccountRepo) Disable(ctx context.Context, id int64) error {
	query, args := r.dialect.Disable(id, time.Now())
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

func (r *localAccountRepo) Delete(ctx context.Context, id int64) error {
	query, args := r.dialect.Delete(id)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

func (r *localAccountRepo) RecordSignIn(ctx context.Context, id int64, ip string) error {
	query, args := r.dialect.RecordSignIn(id, ip, time.Now())
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

func (r *localAccountRepo) PasswordHolders(ctx context.Context) (map[int64]bool, error) {
	query, args := r.dialect.SelectPasswordHolders()
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// signInCounterKeysPerQuery 一次查几个键（SQLite 一条语句能带的参数有上限）
const signInCounterKeysPerQuery = 500

func (r *localAccountRepo) SignInCounters(ctx context.Context, keys []string) (map[string]database.SignInCounter, error) {
	out := map[string]database.SignInCounter{}
	for part := range slices.Chunk(keys, signInCounterKeysPerQuery) {
		if err := r.readCounters(ctx, part, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (r *localAccountRepo) readCounters(ctx context.Context, keys []string, into map[string]database.SignInCounter) error {
	query, args := r.dialect.SelectSignInCounters(keys)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		var fails int
		var first, decay int64
		if err := rows.Scan(&key, &fails, &first, &decay); err != nil {
			return err
		}
		into[key] = database.SignInCounter{Fails: fails, FirstFail: time.Unix(first, 0).UTC(), DecayFrom: time.Unix(decay, 0).UTC()}
	}
	return rows.Err()
}

var _ database.LocalAccountRepository = (*localAccountRepo)(nil)
