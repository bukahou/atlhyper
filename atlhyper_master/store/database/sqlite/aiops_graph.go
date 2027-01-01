// AIOps 依赖图快照 SQLite 方言实现
package sqlite

import "AtlHyper/atlhyper_master/store/database/portable"

type aIOpsGraphDialect struct{ portable.AIOpsGraphDialect }

// Upsert 插入或更新图快照
func (d *aIOpsGraphDialect) Upsert(clusterID string, snapshot []byte) (string, []any) {
	return `INSERT INTO aiops_dependency_graph_snapshots (cluster_id, snapshot, created_at)
		VALUES (?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(cluster_id) DO UPDATE SET
			snapshot = excluded.snapshot,
			created_at = CURRENT_TIMESTAMP`,
		[]any{clusterID, snapshot}
}
