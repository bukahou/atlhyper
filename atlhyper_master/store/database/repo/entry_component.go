package repo

import (
	"context"
	"database/sql"
	"fmt"

	"AtlHyper/atlhyper_master/store/database"
)

type entryComponentRepo struct {
	db      *sql.DB
	dialect database.EntryComponentDialect
	turns   database.WriteTurnDialect
}

func newEntryComponentRepo(db *sql.DB, dialect database.EntryComponentDialect, turns database.WriteTurnDialect) *entryComponentRepo {
	return &entryComponentRepo{db: db, dialect: dialect, turns: turns}
}

func (r *entryComponentRepo) List(ctx context.Context, clusterID string) ([]*database.EntryComponent, error) {
	q, args := r.dialect.SelectByCluster(clusterID)
	return queryRows(ctx, r.db, perRow(r.dialect.ScanRow), q, args...)
}

func (r *entryComponentRepo) Create(ctx context.Context, c *database.EntryComponent, max int) (int64, error) {
	q, args := r.dialect.Insert(c, max)
	res, err := execOneAtATime(ctx, r.db, r.turns, turnEntryComponents, q, args...)
	if err != nil {
		return 0, err
	}
	if n, err := res.RowsAffected(); err != nil || n > 0 {
		return insertedID(res, err)
	}
	// 没写进去：已经有了，或到上限了
	q, args = r.dialect.Exists(c)
	same, err := countRows[int](ctx, r.db, q, args...)
	switch {
	case err != nil:
		return 0, fmt.Errorf("查重: %w", err)
	case same > 0:
		return 0, database.ErrEntryComponentExists
	}
	return 0, database.ErrEntryComponentLimit
}

func (r *entryComponentRepo) Delete(ctx context.Context, clusterID string, id int64) (bool, error) {
	q, args := r.dialect.Delete(clusterID, id)
	return execChanged(ctx, r.db, q, args...)
}

var _ database.EntryComponentRepository = (*entryComponentRepo)(nil)
