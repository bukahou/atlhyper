package repo

import (
	"context"
	"database/sql"
	"fmt"

	"AtlHyper/atlhyper_master/store/database"
)

type nodeBootRepo struct {
	db      *sql.DB
	dialect database.NodeBootDialect
}

func newNodeBootRepo(db *sql.DB, dialect database.NodeBootDialect) *nodeBootRepo {
	return &nodeBootRepo{db: db, dialect: dialect}
}

func (r *nodeBootRepo) ListByCluster(ctx context.Context, clusterID string) ([]database.NodeBoot, error) {
	q, args := r.dialect.ListByCluster(clusterID)
	return queryRows(ctx, r.db, perRow(r.dialect.ScanRow), q, args...)
}

func (r *nodeBootRepo) Upsert(ctx context.Context, rows []database.NodeBoot) error {
	if len(rows) == 0 {
		return nil
	}
	return inTransaction(ctx, r.db, func(tx *sql.Tx) error {
		for _, b := range rows {
			q, args := r.dialect.Upsert(b)
			if _, err := tx.ExecContext(ctx, q, args...); err != nil {
				return fmt.Errorf("写节点开机编号 %s/%s: %w", b.ClusterID, b.Node, err)
			}
		}
		return nil
	})
}

var _ database.NodeBootRepository = (*nodeBootRepo)(nil)
