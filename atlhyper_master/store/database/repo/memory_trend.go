package repo

import (
	"context"
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// memoryTrendRepo 内存走势，见 database.MemoryTrendRepository
type memoryTrendRepo struct {
	db      *sql.DB
	dialect database.MemoryTrendDialect
}

func newMemoryTrendRepo(db *sql.DB, dialect database.MemoryTrendDialect) *memoryTrendRepo {
	return &memoryTrendRepo{db: db, dialect: dialect}
}

func (r *memoryTrendRepo) Save(ctx context.Context, clusterID string, trends []byte, at time.Time) error {
	query, args := r.dialect.Upsert(clusterID, trends, at)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

func (r *memoryTrendRepo) LoadAll(ctx context.Context) (map[string][]byte, error) {
	query, args := r.dialect.SelectAll()
	return queryMap(ctx, r.db, scanPair[string, []byte], query, args...)
}

var _ database.MemoryTrendRepository = (*memoryTrendRepo)(nil)
