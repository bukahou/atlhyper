package repo

import (
	"context"
	"database/sql"
	"fmt"

	"AtlHyper/atlhyper_master/store/database"
)

type codeRegistrationRepo struct {
	db      *sql.DB
	dialect database.CodeRegistrationDialect
}

func newCodeRegistrationRepo(db *sql.DB, dialect database.CodeRegistrationDialect) *codeRegistrationRepo {
	return &codeRegistrationRepo{db: db, dialect: dialect}
}

func (r *codeRegistrationRepo) List(ctx context.Context) ([]database.CodeRegistration, error) {
	q, args := r.dialect.SelectAll()
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []database.CodeRegistration{}
	for rows.Next() {
		reg, err := r.dialect.ScanRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, reg)
	}
	return out, rows.Err()
}

func (r *codeRegistrationRepo) Upsert(ctx context.Context, rows []database.CodeRegistration) error {
	if len(rows) == 0 {
		return nil
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // 提交之后的回滚是空操作
	for _, reg := range rows {
		q, args := r.dialect.Upsert(reg)
		if _, err := tx.ExecContext(ctx, q, args...); err != nil {
			return fmt.Errorf("写登记 %s/%s: %w", reg.Namespace, reg.Service, err)
		}
	}
	return tx.Commit()
}

func (r *codeRegistrationRepo) Delete(ctx context.Context, namespace, service string, env *string) (bool, error) {
	q, args := r.dialect.Delete(namespace, service, env)
	res, err := r.db.ExecContext(ctx, q, args...)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

var _ database.CodeRegistrationRepository = (*codeRegistrationRepo)(nil)
