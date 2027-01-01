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
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]time.Time{}
	for rows.Next() {
		host, at, err := r.dialect.ScanRow(rows)
		if err != nil {
			return nil, err
		}
		out[host] = at
	}
	return out, rows.Err()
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
