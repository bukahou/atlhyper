package sqlite

import (
	"time"

	"AtlHyper/atlhyper_master/store/database/portable"
)

type memoryTrendDialect struct{}

func (memoryTrendDialect) Upsert(clusterID string, trends []byte, at time.Time) (string, []any) {
	return `INSERT INTO aiops_memory_trends (cluster_id, trends, saved_at) VALUES (?, ?, ?)
		ON CONFLICT(cluster_id) DO UPDATE SET trends = excluded.trends, saved_at = excluded.saved_at`, []any{clusterID, trends, portable.UTCStamp(at)}
}

func (memoryTrendDialect) SelectAll() (string, []any) {
	return `SELECT cluster_id, trends FROM aiops_memory_trends`, nil
}
