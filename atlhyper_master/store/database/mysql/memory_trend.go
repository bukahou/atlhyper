package mysql

import (
	"time"

	"AtlHyper/atlhyper_master/store/database/portable"
)

type memoryTrendDialect struct{ portable.MemoryTrendDialect }

func (memoryTrendDialect) Upsert(clusterID string, trends []byte, at time.Time) (string, []any) {
	return `INSERT INTO aiops_memory_trends (cluster_id, trends, saved_at) VALUES (?, ?, ?)
		ON DUPLICATE KEY UPDATE trends = VALUES(trends), saved_at = VALUES(saved_at)`, []any{clusterID, trends, portable.UTCStamp(at)}
}
