package alertcond

import (
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
)

// serviceOptions 「看哪个服务」的选项（model.ServiceOptionsOf）
func serviceOptions(snap *cluster.ClusterSnapshot) []model.ConditionServiceOption {
	return model.ServiceOptionsOf(snap)
}
