package repo

import (
	"context"
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type environmentDismissalRepo struct {
	db      *sql.DB
	dialect database.EnvironmentDismissalDialect
}

func newEnvironmentDismissalRepo(db *sql.DB, dialect database.EnvironmentDismissalDialect) *environmentDismissalRepo {
	return &environmentDismissalRepo{db: db, dialect: dialect}
}

func (r *environmentDismissalRepo) List(ctx context.Context, userID int64, clusterID string) ([]string, error) {
	q, args := r.dialect.SelectItems(userID, clusterID)
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var item string
		if err := rows.Scan(&item); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *environmentDismissalRepo) Save(ctx context.Context, userID int64, clusterID string, items []string, at time.Time) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // 提交过的再退回是空操作
	for _, item := range items {
		q, args := r.dialect.Upsert(userID, clusterID, item, at)
		if _, err := tx.ExecContext(ctx, q, args...); err != nil {
			return err
		}
	}
	return tx.Commit()
}

var _ database.EnvironmentDismissalRepository = (*environmentDismissalRepo)(nil)
