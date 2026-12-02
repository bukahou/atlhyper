package query

import (
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

// withAPMWindow 用按时间窗查到的链路统计覆盖快照里的那份（浅拷贝，不动快照本身）；win 为 nil 时原样返回
func withAPMWindow(snap *cluster.ClusterSnapshot, win *model.APMWindow) *cluster.ClusterSnapshot {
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
