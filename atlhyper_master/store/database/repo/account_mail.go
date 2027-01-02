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
	turns   database.WriteTurnDialect
}

func newAccountMailRepo(db *sql.DB, dialect database.AccountMailDialect, turns database.WriteTurnDialect) *accountMailRepo {
	return &accountMailRepo{db: db, dialect: dialect, turns: turns}
}

func (r *accountMailRepo) Begin(ctx context.Context, kind string, at, since time.Time, limit int) (int64, error) {
	return oneAtATimeWith(ctx, r.db, r.turns, turnAccountMails, func(tx *sql.Tx) (int64, bool, error) {
		id, err := r.dialect.Begin(ctx, tx, kind, at, since, limit)
		return id, err == nil, err
	})
}

func (r *accountMailRepo) Finish(ctx context.Context, id int64, status, errorKind string) error {
	query, args := r.dialect.Finish(id, status, errorKind)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

func (r *accountMailRepo) CountSince(ctx context.Context, kind string, since time.Time) (int, error) {
	query, args := r.dialect.CountSince(kind, since)
	return countRows[int](ctx, r.db, query, args...)
}

func (r *accountMailRepo) NoteOverLimit(ctx context.Context, kind string, at, since time.Time) error {
	query, args := r.dialect.NoteOverLimit(kind, at, since)
	_, err := execOneAtATime(ctx, r.db, r.turns, turnAccountMails, query, args...)
	return err
}

func (r *accountMailRepo) ListRecent(ctx context.Context, limit int) ([]database.AccountMail, error) {
	query, args := r.dialect.ListRecent(limit)
	return queryRows(ctx, r.db, r.dialect.ScanRow, query, args...)
}

func (r *accountMailRepo) DeleteBefore(ctx context.Context, before time.Time) (int64, error) {
	query, args := r.dialect.DeleteBefore(before)
	return execAffected(ctx, r.db, query, args...)
}

var _ database.AccountMailRepository = (*accountMailRepo)(nil)
