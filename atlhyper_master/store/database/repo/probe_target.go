package repo

import (
	"context"
	"database/sql"

	"AtlHyper/atlhyper_master/store/database"
)

type probeTargetRepo struct {
	db      *sql.DB
	dialect database.ProbeTargetDialect
}

func newProbeTargetRepo(db *sql.DB, dialect database.ProbeTargetDialect) *probeTargetRepo {
	return &probeTargetRepo{db: db, dialect: dialect}
}

func (r *probeTargetRepo) List(ctx context.Context, clusterID string) ([]*database.ProbeTarget, error) {
	q, args := r.dialect.SelectByCluster(clusterID)
	return queryRows(ctx, r.db, perRow(r.dialect.ScanRow), q, args...)
}

func (r *probeTargetRepo) Upsert(ctx context.Context, t *database.ProbeTarget) error {
	q, args := r.dialect.Upsert(t)
	_, err := r.db.ExecContext(ctx, q, args...)
	return err
}

var _ database.ProbeTargetRepository = (*probeTargetRepo)(nil)
