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
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, rows.Err()
	}
	return r.dialect.ScanRow(rows)
}

func (r *postmortemRepo) Save(ctx context.Context, p *database.IncidentPostmortem) error {
	q, args := r.dialect.Upsert(p)
	_, err := r.db.ExecContext(ctx, q, args...)
	return err
}

func (r *postmortemRepo) Statuses(ctx context.Context, ids []string) (map[string]string, error) {
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	q, args := r.dialect.Statuses(ids)
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, status string
		if err := rows.Scan(&id, &status); err != nil {
			return nil, err
		}
		out[id] = status
	}
	return out, rows.Err()
}

var _ database.IncidentPostmortemRepository = (*postmortemRepo)(nil)
