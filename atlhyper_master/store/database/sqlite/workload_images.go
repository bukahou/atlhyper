package sqlite

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type workloadImagesDialect struct{}

func (d *Dialect) WorkloadImages() database.WorkloadImagesDialect { return &workloadImagesDialect{} }

func (d *workloadImagesDialect) ListByCluster(clusterID string) (string, []any) {
	return `SELECT entity_key, images, seen_at FROM workload_images WHERE cluster_id = ? ORDER BY entity_key`, []any{clusterID}
}

func (d *workloadImagesDialect) Upsert(clusterID string, w database.WorkloadImages) (string, []any) {
	return `INSERT INTO workload_images (cluster_id, entity_key, images, seen_at) VALUES (?, ?, ?, ?)
			ON CONFLICT(cluster_id, entity_key) DO UPDATE SET images = excluded.images, seen_at = excluded.seen_at`,
		[]any{clusterID, w.EntityKey, w.Images, portable.UTCStamp(w.SeenAt)}
}

func (d *workloadImagesDialect) Delete(clusterID, entityKey string) (string, []any) {
	return `DELETE FROM workload_images WHERE cluster_id = ? AND entity_key = ?`, []any{clusterID, entityKey}
}

func (d *workloadImagesDialect) ScanRow(row interface{ Scan(...any) error }) (database.WorkloadImages, error) {
	var w database.WorkloadImages
	var seenAt string
	err := row.Scan(&w.EntityKey, &w.Images, &seenAt)
	if err != nil {
		return w, err
	}
	if w.SeenAt, err = time.Parse(time.RFC3339, seenAt); err != nil {
		return w, fmt.Errorf("%s 上次见到的镜像的 seen_at %q: %w", w.EntityKey, seenAt, err)
	}
	return w, nil
}

var _ database.WorkloadImagesDialect = (*workloadImagesDialect)(nil)
