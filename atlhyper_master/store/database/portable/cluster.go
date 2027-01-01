// ClusterDialect 里写法通用的语句（集群注册表）
package portable

import (
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type ClusterDialect struct{}

const clusterColumns = "cluster_id, name, description, token_hash, token_prefix, token_issued_at, created_at, updated_at"

func (d *ClusterDialect) Insert(cluster *database.Cluster, now time.Time) (string, []any) {
	stamp := UTCStamp(now)
	return `INSERT INTO clusters (cluster_id, name, description, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		[]any{cluster.ClusterID, cluster.Name, cluster.Description, stamp, stamp}
}

func (d *ClusterDialect) UpdateProfile(clusterID, name, description string, now time.Time) (string, []any) {
	return `UPDATE clusters SET name = ?, description = ?, updated_at = ? WHERE cluster_id = ?`,
		[]any{name, description, UTCStamp(now), clusterID}
}

func (d *ClusterDialect) UpdateToken(clusterID, tokenHash, tokenPrefix string, issuedAt, now time.Time) (string, []any) {
	return `UPDATE clusters SET token_hash = ?, token_prefix = ?, token_issued_at = ?, updated_at = ? WHERE cluster_id = ?`,
		[]any{tokenHash, tokenPrefix, UTCStamp(issuedAt), UTCStamp(now), clusterID}
}

func (d *ClusterDialect) Delete(clusterID string) (string, []any) {
	return "DELETE FROM clusters WHERE cluster_id = ?", []any{clusterID}
}

func (d *ClusterDialect) SelectByID(clusterID string) (string, []any) {
	return "SELECT " + clusterColumns + " FROM clusters WHERE cluster_id = ?", []any{clusterID}
}

func (d *ClusterDialect) SelectByTokenHash(tokenHash string) (string, []any) {
	return "SELECT " + clusterColumns + " FROM clusters WHERE token_hash = ?", []any{tokenHash}
}

func (d *ClusterDialect) SelectAll() (string, []any) {
	return "SELECT " + clusterColumns + " FROM clusters ORDER BY cluster_id", nil
}

func (d *ClusterDialect) ScanRow(rows *sql.Rows) (*database.Cluster, error) {
	cluster := &database.Cluster{}
	var tokenIssuedAt sql.NullString
	var createdAt, updatedAt string
	err := rows.Scan(&cluster.ClusterID, &cluster.Name, &cluster.Description,
		&cluster.TokenHash, &cluster.TokenPrefix, &tokenIssuedAt, &createdAt, &updatedAt)
	if err != nil {
		return nil, err
	}
	if tokenIssuedAt.Valid {
		if issuedAt, err := time.Parse(time.RFC3339, tokenIssuedAt.String); err == nil {
			cluster.TokenIssuedAt = &issuedAt
		}
	}
	cluster.CreatedAt, _ = time.Parse(time.RFC3339, createdAt)
	cluster.UpdatedAt, _ = time.Parse(time.RFC3339, updatedAt)
	return cluster, nil
}
