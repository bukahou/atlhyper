package repo

import (
	"context"
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type probeOpenedRepo struct {
	db      *sql.DB
	dialect database.ProbeOpenedDialect
}

func newProbeOpenedRepo(db *sql.DB, dialect database.ProbeOpenedDialect) *probeOpenedRepo {
	return &probeOpenedRepo{db: db, dialect: dialect}
}

func (r *probeOpenedRepo) List(ctx context.Context, clusterID string) (map[string]time.Time, error) {
	q, args := r.dialect.SelectByCluster(clusterID)
	scan := func(rows *sql.Rows) (string, time.Time, error) { return r.dialect.ScanRow(rows) }
	return queryMap(ctx, r.db, scan, q, args...)
}

func (r *probeOpenedRepo) Save(ctx context.Context, clusterID string, openedAt map[string]time.Time) error {
	for host, at := range openedAt {
		q, args := r.dialect.Upsert(clusterID, host, at)
		if _, err := r.db.ExecContext(ctx, q, args...); err != nil {
			return err
		}
	}
	return nil
}

var _ database.ProbeOpenedRepository = (*probeOpenedRepo)(nil)
