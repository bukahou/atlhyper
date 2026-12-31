package repo

import (
	"context"
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

type hourStatsRepo struct {
	db      *sql.DB
	dialect database.HourStatsDialect
}

func newHourStatsRepo(db *sql.DB, dialect database.HourStatsDialect) *hourStatsRepo {
	return &hourStatsRepo{db: db, dialect: dialect}
}

func (r *hourStatsRepo) Save(ctx context.Context, rows []database.HourStatsRow) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i := range rows {
		q, args := r.dialect.Save(&rows[i])
		if _, err := tx.ExecContext(ctx, q, args...); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (r *hourStatsRepo) Load(ctx context.Context, clusterID, part string, from, to time.Time) ([]database.HourStatsRow, error) {
	q, args := r.dialect.Load(clusterID, part, from, to)
	return queryHourStats(ctx, r.db, q, args, r.dialect.ScanRow)
}

func (r *hourStatsRepo) Keys(ctx context.Context) ([]database.HourStatsKey, error) {
	q, args := r.dialect.Keys()
	return queryHourStats(ctx, r.db, q, args, r.dialect.ScanKey)
}

func queryHourStats[T any](ctx context.Context, db *sql.DB, q string, args []any, scan func(row interface{ Scan(...any) error }) (T, error)) ([]T, error) {
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []T
	for rows.Next() {
		row, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func (r *hourStatsRepo) DeleteBefore(ctx context.Context, parts []string, before time.Time) (deleted int64, err error) {
	for _, part := range parts {
		q, args := r.dialect.DeleteBefore(part, before)
		res, err := r.db.ExecContext(ctx, q, args...)
		if err != nil {
			return deleted, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return deleted, err
		}
		deleted += n
	}
	return deleted, nil
}

var _ database.HourStatsRepository = (*hourStatsRepo)(nil)
