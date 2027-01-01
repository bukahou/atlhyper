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
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*database.ConformanceReport{}
	for rows.Next() {
		row, err := r.dialect.ScanRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

var _ database.ConformanceReportRepository = (*conformanceReportRepo)(nil)
