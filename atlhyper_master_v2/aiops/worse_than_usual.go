package aiops

import (
	"context"
	"time"

	"AtlHyper/model_v3/cluster"
)

// ServiceHourReader 各服务已经过去的整点小时的统计（hourstats.Service 满足），「持续变差」拿它当平时；还没备好的小时为 nil
type ServiceHourReader interface {
	ServicesHour(ctx context.Context, clusterID string, hour time.Time) (*cluster.ServicesHour, error)
}

// 「持续变差」的四种信号（aiops/sustained 写）：和前几天同一时刻、和变差之前都比，差得多并且一直没好
const (
	MetricSustainedErrorRate   = "sustained_error_rate"
	MetricSustainedLatency     = "sustained_latency"
	MetricSustainedRequestDrop = "sustained_request_drop"
	MetricSustainedErrorLogs   = "sustained_error_logs"
)

// SustainedMetrics 「持续变差」的全部信号
var SustainedMetrics = []string{MetricSustainedErrorRate, MetricSustainedLatency, MetricSustainedRequestDrop, MetricSustainedErrorLogs}

// UsualUnit 「比平时差」那几个数的单位
type UsualUnit string

const (
	UsualMs        UsualUnit = "ms"         // P95，毫秒
	UsualPercent   UsualUnit = "percent"    // 错误率，百分数
	UsualPerMinute UsualUnit = "per_minute" // 每分钟请求数
	UsualPer5Min   UsualUnit = "per_5m"     // 每 5 分钟的错误日志条数
)

// WorseThanUsual 「比平时差」的几个数：现在多少、平时多少、从什么时候开始。页面、通知、调查都从这里取，不从文字里读
type WorseThanUsual struct {
	Unit UsualUnit `json:"unit"`
	Now  float64   `json:"now"`
	// SameTime 前几天这个时候（请求量取平时低的，其余取最高的）；没有前几天可比时为 nil
	SameTime *float64 `json:"sameTime"`
	// Days 前几天里有几天可比
	Days int `json:"days"`
	// Earlier 变差之前的几个小时里；那时候请求太少、比不了时为 nil
	Earlier *float64  `json:"earlier"`
	Since   time.Time `json:"since"`
}
