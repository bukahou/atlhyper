package repo

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

type notifyNoticeRepo struct {
	db      *sql.DB
	dialect database.NotifyNoticeDialect
}

func newNotifyNoticeRepo(db *sql.DB, dialect database.NotifyNoticeDialect) *notifyNoticeRepo {
	return &notifyNoticeRepo{db: db, dialect: dialect}
}

func (r *notifyNoticeRepo) Create(ctx context.Context, notice *database.NotifyNotice) error {
	query, args := r.dialect.Insert(notice)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

func (r *notifyNoticeRepo) Get(ctx context.Context, id string) (*database.NotifyNotice, error) {
	query, args := r.dialect.SelectByID(id)
	notice, err := r.dialect.ScanRow(r.db.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return notice, err
}

func (r *notifyNoticeRepo) DeleteBefore(ctx context.Context, before time.Time) (int64, error) {
	query, args := r.dialect.DeleteBefore(before)
	result, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

var _ database.NotifyNoticeRepository = (*notifyNoticeRepo)(nil)
