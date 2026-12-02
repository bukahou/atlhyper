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

// Apply 用按时间窗查到的链路统计覆盖快照里的那份（浅拷贝，不动快照本身）；win 为 nil 时原样返回
func (win *APMWindow) Apply(snap *cluster.ClusterSnapshot) *cluster.ClusterSnapshot {
	if win == nil {
		return snap
	}
	out := *snap
	otel := cluster.OTelSnapshot{}
	if snap.OTel != nil {
		otel = *snap.OTel
	}
	if win.Services != nil {
		otel.APMServices = win.Services
	}
	if win.Topology != nil {
		otel.APMTopology = win.Topology
	}
	if win.Operations != nil {
		otel.APMOperations = win.Operations
	}
	if win.Series != nil {
		series := make([]cluster.APMServiceTimeSeries, 0, len(otel.APMTimeSeries))
		for _, s := range otel.APMTimeSeries {
			if s.Namespace != win.Series.Namespace || s.ServiceName != win.Series.ServiceName {
				series = append(series, s)
			}
		}
		otel.APMTimeSeries = append(series, *win.Series)
	}
	out.OTel = &otel
	return &out
}

// LogsWindow 按顶栏时间窗统计的日志条数（日志页那句结论用；与柱图同一个查询）
type LogsWindow struct {
	Total  int64
	Errors int64 // 按级别类别表算的错误条数
}
