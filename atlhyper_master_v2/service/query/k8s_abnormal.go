package query

import (
	"AtlHyper/atlhyper_master_v2/model/convert"
	"AtlHyper/model_v3/cluster"
)

// abnormalCounts 每类不正常的个数（规则在 convert.AbnormalCounts，命名空间抽屉共用）
func abnormalCounts(snap *cluster.ClusterSnapshot) map[string]*int {
	return convert.AbnormalCounts(snap)
}
