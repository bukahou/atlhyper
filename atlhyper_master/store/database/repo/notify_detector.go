package repo

import (
	"context"
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type notifyDetectorRepo struct {
	db      *sql.DB
	dialect database.NotifyDetectorDialect
}

func newNotifyDetectorRepo(db *sql.DB, dialect database.NotifyDetectorDialect) *notifyDetectorRepo {
	return &notifyDetectorRepo{db: db, dialect: dialect}
}

func (r *notifyDetectorRepo) List(ctx context.Context) (map[string]bool, error) {
	q, args := r.dialect.SelectAll()
	scan := func(rows *sql.Rows) (string, bool, error) {
		key, enabled, err := scanPair[string, int](rows)
		return key, enabled != 0, err
	}
	return queryMap(ctx, r.db, scan, q, args...)
}

func (r *notifyDetectorRepo) Set(ctx context.Context, key string, enabled bool, at time.Time) error {
	q, args := r.dialect.Upsert(key, enabled, at)
	_, err := r.db.ExecContext(ctx, q, args...)
	return err
}

var _ database.NotifyDetectorRepository = (*notifyDetectorRepo)(nil)
