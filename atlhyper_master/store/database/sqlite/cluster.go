// SQLite ClusterDialect 实现（集群注册表）
package sqlite

import (
	"strings"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type clusterDialect struct{ portable.ClusterDialect }

// IsDuplicateKey SQLite 的主键冲突文案形如 "UNIQUE constraint failed: clusters.cluster_id"
func (d *clusterDialect) IsDuplicateKey(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed: clusters.cluster_id")
}

var _ database.ClusterDialect = (*clusterDialect)(nil)
