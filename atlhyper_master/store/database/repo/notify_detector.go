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
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var key string
		var enabled int
		if err := rows.Scan(&key, &enabled); err != nil {
			return nil, err
		}
		out[key] = enabled != 0
	}
	return out, rows.Err()
}

func (r *notifyDetectorRepo) Set(ctx context.Context, key string, enabled bool, at time.Time) error {
	q, args := r.dialect.Upsert(key, enabled, at)
	_, err := r.db.ExecContext(ctx, q, args...)
	return err
}

var _ database.NotifyDetectorRepository = (*notifyDetectorRepo)(nil)
