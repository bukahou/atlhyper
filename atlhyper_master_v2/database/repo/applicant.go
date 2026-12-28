// atlhyper_master_v2/database/repo/applicant.go
// ApplicantRepository、PreapprovedEmailRepository 实现
package repo

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

type applicantRepo struct {
	db      *sql.DB
	dialect database.ApplicantDialect
}

func newApplicantRepo(db *sql.DB, dialect database.ApplicantDialect) *applicantRepo {
	return &applicantRepo{db: db, dialect: dialect}
}

func (r *applicantRepo) List(ctx context.Context) ([]*database.Applicant, error) {
	query, args := r.dialect.SelectApplicants()
	return r.query(ctx, query, args)
}

func (r *applicantRepo) query(ctx context.Context, query string, args []any) ([]*database.Applicant, error) {
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*database.Applicant
	for rows.Next() {
		a, err := r.dialect.ScanApplicant(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (r *applicantRepo) Approve(ctx context.Context, id int64, from, role int) error {
	query, args := r.dialect.Admit(id, from, role, time.Now())
	return changedOne(r.db.ExecContext(ctx, query, args...))
}

func (r *applicantRepo) Reject(ctx context.Context, id int64) error {
	query, args := r.dialect.SetRejected(id, time.Now())
	return changedOne(r.db.ExecContext(ctx, query, args...))
}

func (r *applicantRepo) DeleteRejected(ctx context.Context, id int64) error {
	return r.remove(ctx, id, database.UserStatusRejected)
}

// DeleteWaitingBefore 逐个删：列出来之后、删之前刚被批准或拒绝的不删，也不算在返回的里面
func (r *applicantRepo) DeleteWaitingBefore(ctx context.Context, before time.Time) ([]*database.Applicant, error) {
	query, args := r.dialect.SelectWaitingBefore(before)
	stale, err := r.query(ctx, query, args)
	if err != nil {
		return nil, err
	}
	var deleted []*database.Applicant
	for _, a := range stale {
		switch err := r.remove(ctx, a.ID, database.UserStatusWaiting); {
		case err == nil:
			deleted = append(deleted, a)
		case !errors.Is(err, database.ErrApplicantChanged):
			return deleted, err
		}
	}
	return deleted, nil
}

// remove 在一个事务里删外部身份与账号，两条都只删状态仍是 status 的；第一条是写，先拿到写锁，之后状态不会再变
func (r *applicantRepo) remove(ctx context.Context, id int64, status int) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() // 提交后为空操作
	query, args := r.dialect.DeleteIdentities(id, status)
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return err
	}
	query, args = r.dialect.DeleteApplicant(id, status)
	if err := changedOne(tx.ExecContext(ctx, query, args...)); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *applicantRepo) RecordAttempt(ctx context.Context, id int64) error {
	query, args := r.dialect.RecordAttempt(id, time.Now())
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

func (r *applicantRepo) UsePreapproval(ctx context.Context, id int64, email string) (*database.PreapprovedEmail, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() // 他已经不在等了：名单里的那一条留着
	taken, err := takePreapproved(ctx, tx, r.dialect, email)
	if err != nil || taken == nil {
		return nil, err
	}
	query, args := r.dialect.Admit(id, database.UserStatusWaiting, taken.Role, time.Now())
	switch err := changedOne(tx.ExecContext(ctx, query, args...)); {
	case errors.Is(err, database.ErrApplicantChanged):
		return nil, nil
	case err != nil:
		return nil, err
	}
	return taken, tx.Commit()
}

// changedOne 带着状态条件的一条写：一行都没改 = 已经不是那个状态了
func changedOne(res sql.Result, err error) error {
	n, err := affected(res, err)
	if err == nil && n == 0 {
		return database.ErrApplicantChanged
	}
	return err
}

// rowQuerier *sql.DB 或 *sql.Tx
type rowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// takePreapproved 从名单里去掉这个邮箱并返回那一条；不在名单里返回 (nil, nil)
func takePreapproved(ctx context.Context, on rowQuerier, dialect database.ApplicantDialect, email string) (*database.PreapprovedEmail, error) {
	query, args := dialect.TakePreapproved(database.NormalizeEmail(email))
	taken, err := dialect.ScanPreapproved(on.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return taken, err
}

type preapprovedEmailRepo struct {
	db      *sql.DB
	dialect database.ApplicantDialect
}

func newPreapprovedEmailRepo(db *sql.DB, dialect database.ApplicantDialect) *preapprovedEmailRepo {
	return &preapprovedEmailRepo{db: db, dialect: dialect}
}

func (r *preapprovedEmailRepo) List(ctx context.Context) ([]*database.PreapprovedEmail, error) {
	query, args := r.dialect.SelectPreapproved()
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*database.PreapprovedEmail
	for rows.Next() {
		p, err := r.dialect.ScanPreapproved(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *preapprovedEmailRepo) Add(ctx context.Context, email *database.PreapprovedEmail) error {
	normalized := *email
	normalized.Email = database.NormalizeEmail(email.Email)
	query, args := r.dialect.InsertPreapproved(&normalized, time.Now())
	_, err := r.db.ExecContext(ctx, query, args...)
	if err != nil && r.dialect.IsDuplicateEmail(err) {
		return errors.Join(database.ErrEmailPreapproved, err)
	}
	return err
}

func (r *preapprovedEmailRepo) Remove(ctx context.Context, email string) (*database.PreapprovedEmail, error) {
	taken, err := takePreapproved(ctx, r.db, r.dialect, email)
	if err == nil && taken == nil {
		return nil, database.ErrEmailNotPreapproved
	}
	return taken, err
}

var (
	_ database.ApplicantRepository        = (*applicantRepo)(nil)
	_ database.PreapprovedEmailRepository = (*preapprovedEmailRepo)(nil)
)
