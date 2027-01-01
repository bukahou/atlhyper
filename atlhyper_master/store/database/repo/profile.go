package repo

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type profileRepo struct {
	db      *sql.DB
	dialect database.ProfileDialect
}

func newProfileRepo(db *sql.DB, dialect database.ProfileDialect) *profileRepo {
	return &profileRepo{db: db, dialect: dialect}
}

func (r *profileRepo) Create(ctx context.Context, p *database.Profile) error {
	q, args := r.dialect.Insert(p)
	_, err := r.db.ExecContext(ctx, q, args...)
	return err
}

func (r *profileRepo) Get(ctx context.Context, id string) (*database.Profile, error) {
	q, args := r.dialect.SelectByID(id)
	p, err := r.dialect.ScanFull(r.db.QueryRowContext(ctx, q, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return p, err
}

func (r *profileRepo) ListByService(ctx context.Context, clusterID, namespace, service string, env *string, limit int) ([]*database.Profile, error) {
	q, args := r.dialect.SelectByService(clusterID, namespace, service, env, limit)
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*database.Profile{}
	for rows.Next() {
		p, err := r.dialect.ScanSummary(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *profileRepo) GetByRequester(ctx context.Context, requestedBy string) (*database.Profile, error) {
	q, args := r.dialect.SelectByRequester(requestedBy)
	p, err := r.dialect.ScanSummary(r.db.QueryRowContext(ctx, q, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return p, err
}

func (r *profileRepo) DeleteBefore(ctx context.Context, before time.Time) (int64, error) {
	q, args := r.dialect.DeleteBefore(before)
	res, err := r.db.ExecContext(ctx, q, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

var _ database.ProfileRepository = (*profileRepo)(nil)
