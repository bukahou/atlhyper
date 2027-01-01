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
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []database.NodeBoot{}
	for rows.Next() {
		b, err := r.dialect.ScanRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (r *nodeBootRepo) Upsert(ctx context.Context, rows []database.NodeBoot) error {
	if len(rows) == 0 {
		return nil
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // 提交之后的回滚是空操作
	for _, b := range rows {
		q, args := r.dialect.Upsert(b)
		if _, err := tx.ExecContext(ctx, q, args...); err != nil {
			return fmt.Errorf("写节点开机编号 %s/%s: %w", b.ClusterID, b.Node, err)
		}
	}
	return tx.Commit()
}

var _ database.NodeBootRepository = (*nodeBootRepo)(nil)
