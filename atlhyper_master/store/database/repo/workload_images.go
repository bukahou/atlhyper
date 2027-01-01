package repo

import (
	"context"
	"database/sql"
	"fmt"

	"AtlHyper/atlhyper_master/store/database"
)

type workloadImagesRepo struct {
	db      *sql.DB
	dialect database.WorkloadImagesDialect
}

func newWorkloadImagesRepo(db *sql.DB, dialect database.WorkloadImagesDialect) *workloadImagesRepo {
	return &workloadImagesRepo{db: db, dialect: dialect}
}

func (r *workloadImagesRepo) ListByCluster(ctx context.Context, clusterID string) ([]database.WorkloadImages, error) {
	scan := func(rows *sql.Rows) (database.WorkloadImages, error) {
		w, err := r.dialect.ScanRow(rows)
		w.ClusterID = clusterID
		return w, err
	}
	query, args := r.dialect.ListByCluster(clusterID)
	return queryRows(ctx, r.db, scan, query, args...)
}

func (r *workloadImagesRepo) Save(ctx context.Context, clusterID string, rows []database.WorkloadImages, gone []string) error {
	if len(rows) == 0 && len(gone) == 0 {
		return nil
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // 提交之后的回滚是空操作
	for _, w := range rows {
		query, args := r.dialect.Upsert(clusterID, w)
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			return fmt.Errorf("记 %s 的镜像: %w", w.EntityKey, err)
		}
	}
	for _, key := range gone {
		query, args := r.dialect.Delete(clusterID, key)
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			return fmt.Errorf("删 %s 的镜像: %w", key, err)
		}
	}
	return tx.Commit()
}

var _ database.WorkloadImagesRepository = (*workloadImagesRepo)(nil)
