package repo

import (
	"context"
	"database/sql"
	"fmt"

	"AtlHyper/atlhyper_master/store/database"
)

type entryComponentRepo struct {
	db      *sql.DB
	dialect database.EntryComponentDialect
}

func newEntryComponentRepo(db *sql.DB, dialect database.EntryComponentDialect) *entryComponentRepo {
	return &entryComponentRepo{db: db, dialect: dialect}
}

func (r *entryComponentRepo) List(ctx context.Context, clusterID string) ([]*database.EntryComponent, error) {
	q, args := r.dialect.SelectByCluster(clusterID)
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*database.EntryComponent{}
	for rows.Next() {
		c, err := r.dialect.ScanRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Create 查重、数条数与插入在同一个事务里（两个人同时加也不会超过上限或重复）
func (r *entryComponentRepo) Create(ctx context.Context, c *database.EntryComponent, max int) (int64, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var n int
	q, args := r.dialect.Exists(c)
	if err := tx.QueryRowContext(ctx, q, args...).Scan(&n); err != nil {
		return 0, fmt.Errorf("查重: %w", err)
	}
	if n > 0 {
		return 0, database.ErrEntryComponentExists
	}
	q, args = r.dialect.CountByCluster(c.ClusterID)
	if err := tx.QueryRowContext(ctx, q, args...).Scan(&n); err != nil {
		return 0, fmt.Errorf("数条数: %w", err)
	}
	if n >= max {
		return 0, database.ErrEntryComponentLimit
	}
	q, args = r.dialect.Insert(c)
	res, err := tx.ExecContext(ctx, q, args...)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

func (r *entryComponentRepo) Delete(ctx context.Context, clusterID string, id int64) (bool, error) {
	q, args := r.dialect.Delete(clusterID, id)
	res, err := r.db.ExecContext(ctx, q, args...)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

var _ database.EntryComponentRepository = (*entryComponentRepo)(nil)
