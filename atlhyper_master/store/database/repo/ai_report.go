// AIReport Repository 实现
package repo

import (
	"context"
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type aiReportRepo struct {
	db      *sql.DB
	dialect database.AIReportDialect
}

func newAIReportRepo(db *sql.DB, dialect database.AIReportDialect) *aiReportRepo {
	return &aiReportRepo{db: db, dialect: dialect}
}

func (r *aiReportRepo) Create(ctx context.Context, report *database.AIReport) error {
	query, args := r.dialect.Insert(report)
	result, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return err
	}
	report.ID = id
	return nil
}

func (r *aiReportRepo) CreateIfIncident(ctx context.Context, report *database.AIReport, mark database.IncidentMark) (bool, error) {
	query, args := r.dialect.InsertIfIncident(report, mark)
	result, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return false, err
	}
	if n, err := result.RowsAffected(); err != nil || n == 0 {
		return false, err
	}
	report.ID, err = result.LastInsertId()
	return err == nil, err
}

func (r *aiReportRepo) ListByIncident(ctx context.Context, incidentID string) ([]*database.AIReport, error) {
	query, args := r.dialect.SelectByIncident(incidentID)
	return queryRowsOrNil(ctx, r.db, r.dialect.ScanRow, query, args...)
}

func (r *aiReportRepo) GetByID(ctx context.Context, id int64) (*database.AIReport, error) {
	query, args := r.dialect.SelectByID(id)
	return queryRowOrNil(ctx, r.db, r.dialect.ScanRow, query, args...)
}

func (r *aiReportRepo) DeleteBefore(ctx context.Context, before time.Time) (int64, error) {
	query, args := r.dialect.DeleteBefore(before)
	return execAffected(ctx, r.db, query, args...)
}

func (r *aiReportRepo) ClearStepContentBefore(ctx context.Context, before time.Time) (int64, error) {
	query, args := r.dialect.ClearStepContentBefore(before)
	return execAffected(ctx, r.db, query, args...)
}

func (r *aiReportRepo) ClearOutdated(ctx context.Context, id int64, from string) (bool, error) {
	query, args := r.dialect.ClearOutdated(id, from)
	return execChanged(ctx, r.db, query, args...)
}

func (r *aiReportRepo) ReplaceTrigger(ctx context.Context, id int64, from, to string) (int64, error) {
	query, args := r.dialect.ReplaceTrigger(id, from, to)
	return execAffected(ctx, r.db, query, args...)
}

var _ database.AIReportRepository = (*aiReportRepo)(nil)
