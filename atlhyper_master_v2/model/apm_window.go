// atlhyper_master_v2/model/apm_window.go
// 顶栏选了别的时间窗时，服务页用的那份链路统计（网关按窗口从 Agent 现查）
package model

import (
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// APMWindow 按顶栏时间窗查到的链路统计；为 nil 的项沿用快照（最近 15 分钟 / 1 小时）
type APMWindow struct {
	Services   []apm.APMService
	Topology   *apm.Topology
	Operations []apm.OperationStats          // 只在服务详情查（这个服务的接口）
	Series     *cluster.APMServiceTimeSeries // 只在服务详情查（这个服务的曲线）
}
