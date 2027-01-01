package repo

import (
	"context"
	"database/sql"

	"AtlHyper/atlhyper_master/store/database"
)

type postmortemRepo struct {
	db      *sql.DB
	dialect database.IncidentPostmortemDialect
}

func newPostmortemRepo(db *sql.DB, dialect database.IncidentPostmortemDialect) *postmortemRepo {
	return &postmortemRepo{db: db, dialect: dialect}
}

func (r *postmortemRepo) Get(ctx context.Context, incidentID string) (*database.IncidentPostmortem, error) {
	q, args := r.dialect.Select(incidentID)
	return queryRowOrNil(ctx, r.db, r.dialect.ScanRow, q, args...)
}

func (r *postmortemRepo) Save(ctx context.Context, p *database.IncidentPostmortem) error {
	q, args := r.dialect.Upsert(p)
	_, err := r.db.ExecContext(ctx, q, args...)
	return err
}

func (r *postmortemRepo) Statuses(ctx context.Context, ids []string) (map[string]string, error) {
	if len(ids) == 0 {
		return map[string]string{}, nil
	}
	q, args := r.dialect.Statuses(ids)
	return queryMap(ctx, r.db, scanPair[string, string], q, args...)
}

var _ database.IncidentPostmortemRepository = (*postmortemRepo)(nil)
