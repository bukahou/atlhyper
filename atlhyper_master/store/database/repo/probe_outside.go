package repo

import (
	"context"
	"database/sql"

	"AtlHyper/atlhyper_master/store/database"
)

type probeOutsideRepo struct {
	db      *sql.DB
	dialect database.ProbeOutsideDialect
}

func newProbeOutsideRepo(db *sql.DB, dialect database.ProbeOutsideDialect) *probeOutsideRepo {
	return &probeOutsideRepo{db: db, dialect: dialect}
}

func (r *probeOutsideRepo) List(ctx context.Context, clusterID string) (map[string]*database.ProbeOutside, error) {
	q, args := r.dialect.SelectByCluster(clusterID)
	scan := func(rows *sql.Rows) (string, *database.ProbeOutside, error) {
		outside, err := r.dialect.ScanRow(rows)
		if err != nil {
			return "", nil, err
		}
		return outside.Host, outside, nil
	}
	return queryMap(ctx, r.db, scan, q, args...)
}

func (r *probeOutsideRepo) Save(ctx context.Context, row *database.ProbeOutside) error {
	q, args := r.dialect.Upsert(row)
	_, err := r.db.ExecContext(ctx, q, args...)
	return err
}

func (r *probeOutsideRepo) Delete(ctx context.Context, clusterID, host string) error {
	q, args := r.dialect.Delete(clusterID, host)
	_, err := r.db.ExecContext(ctx, q, args...)
	return err
}

var _ database.ProbeOutsideRepository = (*probeOutsideRepo)(nil)
