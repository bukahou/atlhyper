package alertcond

import (
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

// serviceOptions 「看哪个服务」的选项（与设置 · GitHub 登记服务的选项同一处：model.ServiceOptionsOf）
func serviceOptions(snap *cluster.ClusterSnapshot) []model.ConditionServiceOption {
	return model.ServiceOptionsOf(snap)
}
