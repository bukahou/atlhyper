package repo

import (
	"context"
	"database/sql"

	"AtlHyper/atlhyper_master/store/database"
)

type conformanceReportRepo struct {
	db      *sql.DB
	dialect database.ConformanceReportDialect
}

func newConformanceReportRepo(db *sql.DB, dialect database.ConformanceReportDialect) *conformanceReportRepo {
	return &conformanceReportRepo{db: db, dialect: dialect}
}

func (r *conformanceReportRepo) Save(ctx context.Context, row *database.ConformanceReport) error {
	q, args := r.dialect.Save(row)
	_, err := r.db.ExecContext(ctx, q, args...)
	return err
}

func (r *conformanceReportRepo) List(ctx context.Context) ([]*database.ConformanceReport, error) {
	q, args := r.dialect.List()
	return queryRows(ctx, r.db, perRow(r.dialect.ScanRow), q, args...)
}

var _ database.ConformanceReportRepository = (*conformanceReportRepo)(nil)
