package sqlite

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type workloadImagesDialect struct{ portable.WorkloadImagesDialect }

func (d *Dialect) WorkloadImages() database.WorkloadImagesDialect { return &workloadImagesDialect{} }

func (d *workloadImagesDialect) Upsert(clusterID string, w database.WorkloadImages) (string, []any) {
	return `INSERT INTO workload_images (cluster_id, entity_key, images, seen_at) VALUES (?, ?, ?, ?)
			ON CONFLICT(cluster_id, entity_key) DO UPDATE SET images = excluded.images, seen_at = excluded.seen_at`,
		[]any{clusterID, w.EntityKey, w.Images, portable.UTCStamp(w.SeenAt)}
}

var _ database.WorkloadImagesDialect = (*workloadImagesDialect)(nil)
