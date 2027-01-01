package repo

import (
	"context"
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type accountMailRepo struct {
	db      *sql.DB
	dialect database.AccountMailDialect
}

func newAccountMailRepo(db *sql.DB, dialect database.AccountMailDialect) *accountMailRepo {
	return &accountMailRepo{db: db, dialect: dialect}
}

func (r *accountMailRepo) Begin(ctx context.Context, kind string, at, since time.Time, limit int) (int64, error) {
	query, args := r.dialect.Begin(kind, at, since, limit)
	return returnedID(r.db.QueryRowContext(ctx, query, args...))
}

func (r *accountMailRepo) Finish(ctx context.Context, id int64, status, errorKind string) error {
	query, args := r.dialect.Finish(id, status, errorKind)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

func (r *accountMailRepo) CountSince(ctx context.Context, kind string, since time.Time) (int, error) {
	query, args := r.dialect.CountSince(kind, since)
	var n int
	err := r.db.QueryRowContext(ctx, query, args...).Scan(&n)
	return n, err
}

func (r *accountMailRepo) NoteOverLimit(ctx context.Context, kind string, at, since time.Time) error {
	query, args := r.dialect.NoteOverLimit(kind, at, since)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

func (r *accountMailRepo) ListRecent(ctx context.Context, limit int) ([]database.AccountMail, error) {
	query, args := r.dialect.ListRecent(limit)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []database.AccountMail{}
	for rows.Next() {
		m, err := r.dialect.ScanRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (r *accountMailRepo) DeleteBefore(ctx context.Context, before time.Time) (int64, error) {
	query, args := r.dialect.DeleteBefore(before)
	return affected(r.db.ExecContext(ctx, query, args...))
}

var _ database.AccountMailRepository = (*accountMailRepo)(nil)
