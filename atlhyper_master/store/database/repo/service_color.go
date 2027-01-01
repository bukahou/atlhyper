package repo

import (
	"context"
	"database/sql"
	"fmt"

	"AtlHyper/atlhyper_master/store/database"
)

type serviceColorRepo struct {
	db      *sql.DB
	dialect database.ServiceColorDialect
}

func newServiceColorRepo(db *sql.DB, dialect database.ServiceColorDialect) *serviceColorRepo {
	return &serviceColorRepo{db: db, dialect: dialect}
}

func (r *serviceColorRepo) List(ctx context.Context) ([]database.ServiceColor, error) {
	q, args := r.dialect.SelectAll()
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("读服务的颜色: %w", err)
	}
	return collectRows(rows, nil, perRow(r.dialect.ScanRow))
}

func (r *serviceColorRepo) Upsert(ctx context.Context, rows []database.ServiceColor) error {
	return r.each(ctx, rows, r.dialect.Upsert)
}

func (r *serviceColorRepo) Delete(ctx context.Context, rows []database.ServiceColor) error {
	return r.each(ctx, rows, r.dialect.Delete)
}

func (r *serviceColorRepo) each(ctx context.Context, rows []database.ServiceColor, build func(database.ServiceColor) (string, []any)) error {
	if len(rows) == 0 {
		return nil
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // 提交之后的回滚是空操作
	for _, row := range rows {
		q, args := build(row)
		if _, err := tx.ExecContext(ctx, q, args...); err != nil {
			return fmt.Errorf("服务 %s/%s 的颜色: %w", row.App, row.Service, err)
		}
	}
	return tx.Commit()
}
