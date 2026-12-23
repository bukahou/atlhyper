// hour_stats.go 按整点小时的日志条数：长的时间范围由各小时相加，不必每次把整段重扫一遍。

package log

// 按小时的统计分两份
const (
	HourPartLevels = "levels" // 各服务各级别的条数
	HourPartCounts = "counts" // 每小时一共多少条（核对存下的小时还对不对）
)

// HourLogs 一小时里一个（服务，命名空间，环境，级别）的条数
type HourLogs struct {
	Hour        int64  `json:"t"` // 整点，Unix 秒
	Service     string `json:"name,omitempty"`
	Namespace   string `json:"ns,omitempty"`
	Environment string `json:"env,omitempty"`
	Severity    string `json:"sev,omitempty"` // 日志里写的级别原样（SeverityText）
	Count       int64  `json:"n"`
}

// HourLogCount 一小时一共多少条
type HourLogCount struct {
	Hour  int64 `json:"t"`
	Count int64 `json:"n"`
}

// HourStats 一次按小时查询的结果：要了哪份就带哪份
type HourStats struct {
	Scheme int            `json:"scheme"`
	Levels []HourLogs     `json:"levels,omitempty"`
	Counts []HourLogCount `json:"counts,omitempty"`
	// Truncated 行数到了上限、后面的没有取到：不能拿来合
	Truncated bool `json:"truncated,omitempty"`
}

// HourStatsScheme 取法（分组键）的版本：改了要加一，主控按它认出旧取法存下的小时
const HourStatsScheme = 1
