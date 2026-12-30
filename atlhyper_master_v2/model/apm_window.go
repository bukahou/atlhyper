// atlhyper_master_v2/model/apm_window.go
// 顶栏选了别的时间窗时，服务页用的那份链路统计（网关按窗口从 Agent 现查）
package model

import (
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// APMWindow 按顶栏时间窗查到的链路统计；为 nil 的项沿用快照（最近 15 分钟）
type APMWindow struct {
	Services   []apm.APMService
	Topology   *apm.Topology
	Operations []apm.OperationStats // 只在服务详情查（这个服务的接口）
	// Series 按同一个时间窗分桶的曲线（列表查各服务的，详情只查这个服务的），每点是那一桶里的请求；
	// 给了时整份换掉快照里最近 1 小时的滚动采样
	Series []cluster.APMServiceTimeSeries
	// Range 数与曲线取的哪段时间（顶栏的时间窗；没给时是快照的最近 15 分钟）
	Range *DataWindow
}

// ServiceSeriesOf 把 Agent 给的分桶曲线换成快照里的曲线形状（带上桶长）
func ServiceSeriesOf(src []apm.ServiceTimeSeries) []cluster.APMServiceTimeSeries {
	out := make([]cluster.APMServiceTimeSeries, 0, len(src))
	for _, s := range src {
		pts := make([]cluster.APMTimePoint, 0, len(s.Points))
		for _, p := range s.Points {
			pts = append(pts, cluster.APMTimePoint{Timestamp: p.Timestamp, RPS: p.RPS, SuccessRate: p.SuccessRate, AvgMs: p.AvgMs,
				P50Ms: p.P50Ms, P95Ms: p.P95Ms, P99Ms: p.P99Ms, ErrorCount: p.ErrorCount, Weight: p.Weight})
		}
		out = append(out, cluster.APMServiceTimeSeries{ServiceName: s.Service, Namespace: s.Namespace, Environment: s.Environment, StepSeconds: s.StepSeconds, Points: pts})
	}
	return out
}

// SnapshotSeriesStepSeconds 快照里的曲线（Agent 汇聚）每分钟一点
const SnapshotSeriesStepSeconds = 60

// SeriesStepOf 一条曲线每点覆盖多长（秒）；快照的汇聚曲线为每分钟
func SeriesStepOf(ts *cluster.APMServiceTimeSeries) int64 {
	if ts == nil || ts.StepSeconds <= 0 {
		return SnapshotSeriesStepSeconds
	}
	return ts.StepSeconds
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
		otel.APMTimeSeries = win.Series
	}
	out.OTel = &otel
	return &out
}

// LogsWindow 按顶栏时间窗统计的日志条数（日志页那句结论用；与柱图同一个查询）
type LogsWindow struct {
	Total  int64
	Errors int64 // 按级别类别表算的错误条数
}

// LogsFilter 日志页柱图的筛选条件（那句结论与柱图同一组）：空串 = 不筛；Env nil = 全部环境，指向空串 = 只要没报环境的
type LogsFilter struct {
	Service, Namespace, Level, Query string
	Env                              *string
	// EnvGroup 只要这一组环境的（apm.EnvGroupOf）；空 = 不按组筛
	EnvGroup string
	// Kind 要哪一类日志（command.LogKind*；空 = 都数）：按关键词数时按看的人的权限给（LogKindFor），不是页面上的筛选
	Kind string
}

// Any 有没有任何一项筛选
func (f LogsFilter) Any() bool {
	return f.Service != "" || f.Namespace != "" || f.Level != "" || f.Query != "" || f.Env != nil || f.EnvGroup != ""
}
