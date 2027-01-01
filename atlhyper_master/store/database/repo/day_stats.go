package repo

import (
	"context"
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type dayStatsRepo struct {
	db      *sql.DB
	dialect database.DayStatsDialect
}

func newDayStatsRepo(db *sql.DB, dialect database.DayStatsDialect) *dayStatsRepo {
	return &dayStatsRepo{db: db, dialect: dialect}
}

func (r *dayStatsRepo) Save(ctx context.Context, rows []database.DayStatsRow) error {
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

func (r *dayStatsRepo) Load(ctx context.Context, clusterID, part string, from, to time.Time) ([]database.DayStatsRow, error) {
	q, args := r.dialect.Load(clusterID, part, from, to)
	return queryStats(ctx, r.db, q, args, r.dialect.ScanRow)
}

func (r *dayStatsRepo) Keys(ctx context.Context) ([]database.DayStatsKey, error) {
	q, args := r.dialect.Keys()
	return queryStats(ctx, r.db, q, args, r.dialect.ScanKey)
}

func (r *dayStatsRepo) DeleteBefore(ctx context.Context, before time.Time) (int64, error) {
	q, args := r.dialect.DeleteBefore(before)
	res, err := r.db.ExecContext(ctx, q, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

var _ database.DayStatsRepository = (*dayStatsRepo)(nil)
