package repo

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type workloadImagesRepo struct{ db *sql.DB }

func (r *workloadImagesRepo) ListByCluster(ctx context.Context, clusterID string) ([]database.WorkloadImages, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT entity_key, images, seen_at FROM workload_images WHERE cluster_id = ? ORDER BY entity_key`, clusterID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []database.WorkloadImages{}
	for rows.Next() {
		w := database.WorkloadImages{ClusterID: clusterID}
		var seenAt string
		if err := rows.Scan(&w.EntityKey, &w.Images, &seenAt); err != nil {
			return nil, err
		}
		if w.SeenAt, err = time.Parse(time.RFC3339, seenAt); err != nil {
			return nil, fmt.Errorf("%s 上次见到的镜像的 seen_at %q: %w", w.EntityKey, seenAt, err)
		}
		out = append(out, w)
	}
	return out, rows.Err()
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
		if _, err := tx.ExecContext(ctx, `INSERT INTO workload_images (cluster_id, entity_key, images, seen_at) VALUES (?, ?, ?, ?)
			ON CONFLICT(cluster_id, entity_key) DO UPDATE SET images = excluded.images, seen_at = excluded.seen_at`,
			clusterID, w.EntityKey, w.Images, database.Stamp(w.SeenAt)); err != nil {
			return fmt.Errorf("记 %s 的镜像: %w", w.EntityKey, err)
		}
	}
	for _, key := range gone {
		if _, err := tx.ExecContext(ctx, `DELETE FROM workload_images WHERE cluster_id = ? AND entity_key = ?`, clusterID, key); err != nil {
			return fmt.Errorf("删 %s 的镜像: %w", key, err)
		}
	}
	return tx.Commit()
}

var _ database.WorkloadImagesRepository = (*workloadImagesRepo)(nil)
