package query

import (
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

// withAPMWindow 用按时间窗查到的链路统计覆盖快照里的那份（见 model.APMWindow.Apply）
func withAPMWindow(snap *cluster.ClusterSnapshot, win *model.APMWindow) *cluster.ClusterSnapshot {
	return win.Apply(snap)
}
