package repo

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type clusterWatchRepo struct {
	db      *sql.DB
	dialect database.ClusterWatchDialect
}

func newClusterWatchRepo(db *sql.DB, dialect database.ClusterWatchDialect) *clusterWatchRepo {
	return &clusterWatchRepo{db: db, dialect: dialect}
}

func (r *clusterWatchRepo) StartedAt(ctx context.Context, clusterID string) (time.Time, error) {
	q, args := r.dialect.SelectStartedAt(clusterID)
	var stored string
	err := r.db.QueryRowContext(ctx, q, args...).Scan(&stored)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	return r.dialect.ParseStartedAt(stored)
}

func (r *clusterWatchRepo) Start(ctx context.Context, clusterID string, at time.Time) error {
	q, args := r.dialect.InsertIfAbsent(clusterID, at)
	_, err := r.db.ExecContext(ctx, q, args...)
	return err
}

var _ database.ClusterWatchRepository = (*clusterWatchRepo)(nil)
