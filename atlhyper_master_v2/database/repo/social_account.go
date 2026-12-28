// atlhyper_master_v2/database/repo/social_account.go
// SocialAccountRepository 实现（users 表里 kind = social 的行，与它们的外部身份）
package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

type socialAccountRepo struct {
	db         *sql.DB
	dialect    database.SocialAccountDialect
	applicants database.ApplicantDialect
}

func newSocialAccountRepo(db *sql.DB, dialect database.SocialAccountDialect, applicants database.ApplicantDialect) *socialAccountRepo {
	return &socialAccountRepo{db: db, dialect: dialect, applicants: applicants}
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

func (r *socialAccountRepo) CreateWithIdentity(ctx context.Context, user *database.SocialUser, identity *database.SocialIdentity) error {
	return r.create(ctx, user, identity, func(_ *sql.Tx, created *database.SocialUser, now time.Time) (string, []any, error) {
		query, args := r.dialect.InsertUser(created, now)
		return query, args, nil
	})
}

func (r *socialAccountRepo) CreateApplicant(ctx context.Context, user *database.SocialUser, identity *database.SocialIdentity) (*database.PreapprovedEmail, error) {
	var used *database.PreapprovedEmail
	err := r.create(ctx, user, identity, func(tx *sql.Tx, created *database.SocialUser, now time.Time) (query string, args []any, err error) {
		if created.EmailVerified && created.Email != "" {
			if used, err = takePreapproved(ctx, tx, r.applicants, created.Email); err != nil {
				return "", nil, fmt.Errorf("查预先批准的名单: %w", err)
			}
		}
		if used != nil {
			created.Status, created.Role = database.UserStatusActive, used.Role
			query, args = r.dialect.InsertUser(created, now)
		} else {
			created.Status, created.Role = database.UserStatusWaiting, 0
			query, args = r.dialect.InsertWaiting(created, database.MaxWaitingApplicants, now)
		}
		return query, args, nil
	})
	if err != nil {
		return nil, err
	}
	return used, nil
}

// insertAccount 给出写账号的那条语句；可以先在同一个事务里做别的，并改 created 的状态与等级。那条语句一行都没写 = 等批准的人满了
type insertAccount func(tx *sql.Tx, created *database.SocialUser, now time.Time) (query string, args []any, err error)

func (r *socialAccountRepo) create(ctx context.Context, user *database.SocialUser, identity *database.SocialIdentity, insert insertAccount) error {
	now := time.Now().UTC().Truncate(time.Second) // 与存进库的同一精度
	newUser, newIdentity := *user, *identity
	newIdentity.CreatedAt = now
	err := r.insertBoth(ctx, &newUser, &newIdentity, now, insert)
	if err != nil {
		if r.dialect.IsDuplicate(err) {
			return r.whichTaken(ctx, user, identity, err)
		}
		return err
	}
	*user, *identity = newUser, newIdentity
	return nil
}

// insertBoth 事务的第一条语句是写：先拿到写锁，后来的那个等它提交完才撞约束
func (r *socialAccountRepo) insertBoth(ctx context.Context, user *database.SocialUser, identity *database.SocialIdentity, now time.Time, insert insertAccount) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() // 提交后为空操作

	query, args, err := insert(tx, user, now)
	if err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("建第三方账号: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return database.ErrTooManyWaiting
	}
	if user.ID, err = res.LastInsertId(); err != nil {
		return err
	}
	identity.UserID = user.ID
	query, args = r.dialect.InsertIdentity(identity)
	if identity.ID, err = insertedID(tx.ExecContext(ctx, query, args...)); err != nil {
		return fmt.Errorf("记外部身份: %w", err)
	}
	return tx.Commit()
}

// whichTaken 撞了唯一约束：约束的结果码不带是哪一列，回头逐项查
func (r *socialAccountRepo) whichTaken(ctx context.Context, user *database.SocialUser, identity *database.SocialIdentity, cause error) error {
	internalID, err := r.any(ctx, r.dialect.CountByInternalID, user.InternalID)
	if err != nil {
		return fmt.Errorf("%w（重查稳定键也失败: %w）", cause, err)
	}
	if internalID {
		return fmt.Errorf("%w: %w", database.ErrInternalIDTaken, cause)
	}
	existing, err := r.FindIdentity(ctx, identity.Issuer, identity.Subject)
	if err != nil {
		return fmt.Errorf("%w（重查外部身份也失败: %w）", cause, err)
	}
	if existing != nil {
		return fmt.Errorf("%w: %w", database.ErrIdentityExists, cause)
	}
	return fmt.Errorf("%w: %w", database.ErrUsernameTaken, cause)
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
