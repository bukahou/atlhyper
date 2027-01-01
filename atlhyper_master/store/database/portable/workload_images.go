package portable

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type WorkloadImagesDialect struct{}

func (d *WorkloadImagesDialect) ListByCluster(clusterID string) (string, []any) {
	return `SELECT entity_key, images, seen_at FROM workload_images WHERE cluster_id = ? ORDER BY entity_key`, []any{clusterID}
}

func (d *WorkloadImagesDialect) Delete(clusterID, entityKey string) (string, []any) {
	return `DELETE FROM workload_images WHERE cluster_id = ? AND entity_key = ?`, []any{clusterID, entityKey}
}

func (d *WorkloadImagesDialect) ScanRow(row interface{ Scan(...any) error }) (database.WorkloadImages, error) {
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
