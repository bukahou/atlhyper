// AuditRepository 实现
package repo

import (
	"context"
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type auditRepo struct {
	db      *sql.DB
	dialect database.AuditDialect
}

func newAuditRepo(db *sql.DB, dialect database.AuditDialect) *auditRepo {
	return &auditRepo{db: db, dialect: dialect}
}

func (r *auditRepo) Create(ctx context.Context, log *database.AuditLog) error {
	query, args := r.dialect.Insert(log)
	result, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	id, _ := result.LastInsertId()
	log.ID = id
	return nil
}

func (r *auditRepo) List(ctx context.Context, opts database.AuditQueryOpts) ([]*database.AuditLog, error) {
	query, args := r.dialect.List(opts)
	return queryRowsOrNil(ctx, r.db, r.dialect.ScanRow, query, args...)
}

func (r *auditRepo) Count(ctx context.Context, opts database.AuditQueryOpts) (int64, error) {
	query, args := r.dialect.Count(opts)
	return countRows[int64](ctx, r.db, query, args...)
}

func (r *auditRepo) DeleteBefore(ctx context.Context, before time.Time) (int64, error) {
	query, args := r.dialect.DeleteBefore(before)
	return execAffected(ctx, r.db, query, args...)
}
