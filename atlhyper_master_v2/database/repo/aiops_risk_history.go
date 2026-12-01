package repo

import (
	"context"
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

type aiopsRiskHistoryRepo struct {
	db      *sql.DB
	dialect database.AIOpsRiskHistoryDialect
}

func newAIOpsRiskHistoryRepo(db *sql.DB, dialect database.AIOpsRiskHistoryDialect) *aiopsRiskHistoryRepo {
	return &aiopsRiskHistoryRepo{db: db, dialect: dialect}
}

func (r *aiopsRiskHistoryRepo) Record(ctx context.Context, clusterID string, at time.Time, score float64) error {
	query, args := r.dialect.Upsert(clusterID, at, score)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

func (r *aiopsRiskHistoryRepo) ListSince(ctx context.Context, clusterID string, since time.Time) ([]database.RiskPoint, error) {
	query, args := r.dialect.ListSince(clusterID, since)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []database.RiskPoint{}
	for rows.Next() {
		p, err := r.dialect.ScanRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *aiopsRiskHistoryRepo) DeleteBefore(ctx context.Context, before time.Time) (int64, error) {
	query, args := r.dialect.DeleteBefore(before)
	res, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

var _ database.AIOpsRiskHistoryRepository = (*aiopsRiskHistoryRepo)(nil)
