// MySQL ClusterDialect 实现（集群注册表）
package mysql

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type clusterDialect struct{ portable.ClusterDialect }

// IsDuplicateKey 这张表还有一个唯一的是令牌哈希：两样的错误码相同，撞在令牌上要随机数重了才会
func (d *clusterDialect) IsDuplicateKey(err error) bool {
	return violatesUnique(err)
}

var _ database.ClusterDialect = (*clusterDialect)(nil)
