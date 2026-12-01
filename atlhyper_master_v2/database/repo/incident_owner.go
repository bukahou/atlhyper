package repo

import (
	"context"
	"database/sql"
	"errors"

	"AtlHyper/atlhyper_master_v2/database"
)

type incidentOwnerRepo struct {
	db      *sql.DB
	dialect database.IncidentOwnerDialect
}

func newIncidentOwnerRepo(db *sql.DB, dialect database.IncidentOwnerDialect) *incidentOwnerRepo {
	return &incidentOwnerRepo{db: db, dialect: dialect}
}

func (r *incidentOwnerRepo) Get(ctx context.Context, id string) (*database.IncidentOwner, error) {
	q, args := r.dialect.Select(id)
	o, err := r.dialect.ScanRow(r.db.QueryRowContext(ctx, q, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return o, err
}

func (r *incidentOwnerRepo) GetMany(ctx context.Context, ids []string) (map[string]*database.IncidentOwner, error) {
	out := map[string]*database.IncidentOwner{}
	if len(ids) == 0 {
		return out, nil
	}
	q, args := r.dialect.SelectMany(ids)
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		o, err := r.dialect.ScanRow(rows)
		if err != nil {
			return nil, err
		}
		out[o.IncidentID] = o
	}
	return out, rows.Err()
}

func (r *incidentOwnerRepo) Set(ctx context.Context, o *database.IncidentOwner) error {
	q, args := r.dialect.Upsert(o)
	_, err := r.db.ExecContext(ctx, q, args...)
	return err
}

func (r *incidentOwnerRepo) Delete(ctx context.Context, id string) error {
	q, args := r.dialect.Delete(id)
	_, err := r.db.ExecContext(ctx, q, args...)
	return err
}

var _ database.IncidentOwnerRepository = (*incidentOwnerRepo)(nil)
