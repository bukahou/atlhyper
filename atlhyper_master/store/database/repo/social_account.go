// atlhyper_master_v2/database/repo/social_account.go
// SocialAccountRepository 实现（users 表里 kind = social 的行，与它们的外部身份）
package repo

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type socialAccountRepo struct {
	db      *sql.DB
	dialect database.SocialAccountDialect
}

func newSocialAccountRepo(db *sql.DB, dialect database.SocialAccountDialect) *socialAccountRepo {
	return &socialAccountRepo{db: db, dialect: dialect}
}

func (r *socialAccountRepo) FindIdentity(ctx context.Context, issuer, subject string) (*database.SocialIdentity, error) {
	query, args := r.dialect.SelectIdentity(issuer, subject)
	identity, err := r.dialect.ScanIdentity(r.db.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return identity, err
}

func (r *socialAccountRepo) GetByID(ctx context.Context, id int64) (*database.SocialUser, error) {
	query, args := r.dialect.SelectByID(id)
	user, err := r.dialect.ScanUser(r.db.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return user, err
}

func (r *socialAccountRepo) UsernameTaken(ctx context.Context, username string) (bool, error) {
	return r.any(ctx, r.dialect.CountByUsername, username)
}

func (r *socialAccountRepo) HasIssuer(ctx context.Context, issuer string) (bool, error) {
	return r.any(ctx, r.dialect.CountByIssuer, issuer)
}

func (r *socialAccountRepo) UpdateProfile(ctx context.Context, id int64, profile database.SocialProfile) error {
	query, args := r.dialect.UpdateProfile(id, profile, time.Now())
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

func (r *socialAccountRepo) RecordSignIn(ctx context.Context, id int64, upstream, ip string) error {
	query, args := r.dialect.RecordSignIn(id, upstream, ip, time.Now())
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

// any 数出来有没有
func (r *socialAccountRepo) any(ctx context.Context, count func(string) (string, []any), value string) (bool, error) {
	query, args := count(value)
	var n int
	err := r.db.QueryRowContext(ctx, query, args...).Scan(&n)
	return n > 0, err
}

func insertedID(res sql.Result, err error) (int64, error) {
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

var _ database.SocialAccountRepository = (*socialAccountRepo)(nil)
