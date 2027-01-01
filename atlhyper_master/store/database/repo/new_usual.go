package repo

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type newUsualRepo struct {
	db      *sql.DB
	dialect database.NewUsualDialect
}

func newNewUsualRepo(db *sql.DB, dialect database.NewUsualDialect) *newUsualRepo {
	return &newUsualRepo{db: db, dialect: dialect}
}

func (r *newUsualRepo) inTx(ctx context.Context, do func(tx *sql.Tx) error) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // 提交之后的回滚是空操作
	if err := do(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *newUsualRepo) Add(ctx context.Context, rows []*database.NewUsual) error {
	return r.inTx(ctx, func(tx *sql.Tx) error {
		for _, row := range rows {
			q, args := r.dialect.Insert(row)
			res, err := tx.ExecContext(ctx, q, args...)
			if err != nil {
				return fmt.Errorf("记下新的平时 %s %s: %w", row.ServiceKey, row.Metric, err)
			}
			if row.ID, err = res.LastInsertId(); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *newUsualRepo) End(ctx context.Context, ids []int64, at time.Time, reason, by string) error {
	return r.inTx(ctx, func(tx *sql.Tx) error {
		for _, id := range ids {
			q, args := r.dialect.End(id, at, reason, by)
			if _, err := tx.ExecContext(ctx, q, args...); err != nil {
				return fmt.Errorf("新的平时 %d 不算数了，没记下: %w", id, err)
			}
		}
		return nil
	})
}

func (r *newUsualRepo) ListByIncident(ctx context.Context, incidentID string) ([]*database.NewUsual, error) {
	return r.list(ctx)(r.dialect.SelectByIncident(incidentID))
}

func (r *newUsualRepo) ListSince(ctx context.Context, since time.Time) ([]*database.NewUsual, error) {
	return r.list(ctx)(r.dialect.SelectSince(since))
}

func (r *newUsualRepo) list(ctx context.Context) func(query string, args []any) ([]*database.NewUsual, error) {
	return func(query string, args []any) ([]*database.NewUsual, error) {
		rows, err := r.db.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []*database.NewUsual
		for rows.Next() {
			n, err := r.dialect.ScanRow(rows)
			if err != nil {
				return nil, err
			}
			out = append(out, n)
		}
		return out, rows.Err()
	}
}

var _ database.NewUsualRepository = (*newUsualRepo)(nil)
