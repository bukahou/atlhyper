package alertcond

import (
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

// serviceOptions 「看哪个服务」的选项（model.ServiceOptionsOf）
func serviceOptions(snap *cluster.ClusterSnapshot) []model.ConditionServiceOption {
	return model.ServiceOptionsOf(snap)
}
