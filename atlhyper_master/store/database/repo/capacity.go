package repo

import (
	"context"
	"database/sql"
	"errors"

	"AtlHyper/atlhyper_master/store/database"
)

type capacityResultRepo struct {
	db      *sql.DB
	dialect database.CapacityResultDialect
}

func newCapacityResultRepo(db *sql.DB, dialect database.CapacityResultDialect) *capacityResultRepo {
	return &capacityResultRepo{db: db, dialect: dialect}
}

func (r *capacityResultRepo) Upsert(ctx context.Context, row *database.CapacityResult) error {
	q, args := r.dialect.Upsert(row)
	_, err := r.db.ExecContext(ctx, q, args...)
	return err
}

func (r *capacityResultRepo) List(ctx context.Context, clusterID, kind string) ([]*database.CapacityResult, error) {
	q, args := r.dialect.List(clusterID, kind)
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*database.CapacityResult{}
	for rows.Next() {
		row, err := r.dialect.ScanRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func (r *capacityResultRepo) Get(ctx context.Context, clusterID, kind, key string) (*database.CapacityResult, error) {
	q, args := r.dialect.Get(clusterID, kind, key)
	row, err := r.dialect.ScanRow(r.db.QueryRowContext(ctx, q, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return row, err
}

func (r *capacityResultRepo) Delete(ctx context.Context, clusterID, kind, key string) error {
	q, args := r.dialect.Delete(clusterID, kind, key)
	_, err := r.db.ExecContext(ctx, q, args...)
	return err
}

var _ database.CapacityResultRepository = (*capacityResultRepo)(nil)
