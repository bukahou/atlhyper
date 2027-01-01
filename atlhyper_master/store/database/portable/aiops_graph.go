// AIOps 依赖图快照里写法通用的语句
package portable

import "database/sql"

// AIOpsGraphDialect AIOps 依赖图
type AIOpsGraphDialect struct{}

// SelectByCluster 按集群查询图快照
func (d *AIOpsGraphDialect) SelectByCluster(clusterID string) (string, []any) {
	return `SELECT cluster_id, snapshot FROM aiops_dependency_graph_snapshots WHERE cluster_id = ?`,
		[]any{clusterID}
}

// SelectAllClusterIDs 查询所有集群 ID
func (d *AIOpsGraphDialect) SelectAllClusterIDs() (string, []any) {
	return `SELECT cluster_id FROM aiops_dependency_graph_snapshots`, nil
}

// ScanSnapshot 扫描图快照行
func (d *AIOpsGraphDialect) ScanSnapshot(rows *sql.Rows) (string, []byte, error) {
	var clusterID string
	var data []byte
	err := rows.Scan(&clusterID, &data)
	return clusterID, data, err
}
