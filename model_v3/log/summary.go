// model_v3/log/summary.go
// 日志统计摘要类型
package log

import "time"

// SummaryWindow 快照里日志摘要覆盖的时间：Agent 按它统计，Master 据此判断摘要能不能当作某段时间的数
const SummaryWindow = 5 * time.Minute

// DefaultWindow 日志查询不给时间时看多久：日志页的列表、柱图、那句结论（带筛选现查时）与 Agent 的默认都按它
const DefaultWindow = 15 * time.Minute

// MaxServiceErrors 日志概要里按服务的错误数最多带几个服务（错误数最多的前几名，控制快照大小）。
// 清单到了这个数可能截掉了别的出错服务，主控据此不把「不在清单里」当成没有错误
const MaxServiceErrors = 50

// Summary 日志统计摘要（SummaryWindow 窗口）
type Summary struct {
	TotalEntries   int64            `json:"totalEntries"`
	SeverityCounts map[string]int64 `json:"severityCounts"` // {"ERROR": 10, "WARN": 50, ...}
	TopServices    []ServiceCount   `json:"topServices"`    // Top 10 服务按日志量排序
	// LatestAt 最新一条日志的时间；这段时间里没有日志（拿不到时间）时为 nil，⛔ 不给零值
	LatestAt *time.Time `json:"latestAt"`

	// ServiceErrors 按服务的 ERROR 日志数：时间窗与「什么算 ERROR」同 SeverityCounts["ERROR"]，
	// 按错误数从多到少，只含错误数最多的若干个服务（条数上限由 Agent 的查询定），没有错误的服务不在其中。
	// 旧版 Agent 不带此字段，解出来是 nil
	ServiceErrors []ServiceErrorCount `json:"serviceErrors"`
	// ServiceErrorsAt ServiceErrors 查到哪一刻为止（Agent 的钟）；旧版 Agent 不带。随 cluster.ServiceMinutes 上报
	ServiceErrorsAt time.Time `json:"-"`

	// ByNamespace 按命名空间的日志条数（同一时间窗），从多到少，最多若干个；旧版 Agent 不带此字段，解出来是 nil
	ByNamespace []NamespaceCount `json:"byNamespace"`

	// ServiceLatest 这段时间里打过日志的各服务的最新一条的时间（按服务名，与 TopServices 同一条查询，条数上限 MaxLogServices；
	// 没有服务名的不在其中）。主控据此记各服务日志平时最长的空档；旧版 Agent 不带此字段，解出来是 nil
	ServiceLatest []ServiceLatest `json:"serviceLatest,omitempty"`
}

// MaxLogServices 按服务的日志概要（TopServices 与 ServiceLatest 同一条查询）最多取几个服务
const MaxLogServices = 500

// MaxTopServices TopServices 带几个（按日志量从多到少）
const MaxTopServices = 10

// ServiceLatest 一个服务这段时间里最新一条日志的时间
type ServiceLatest struct {
	Service  string    `json:"service"`
	LatestAt time.Time `json:"latestAt"`
}

// NamespaceCount 一个命名空间的日志条数（命名空间与 APM 服务同一取法）
type NamespaceCount struct {
	Namespace string `json:"namespace"`
	Count     int64  `json:"count"`
}

// ServiceCount 服务日志计数
type ServiceCount struct {
	Service string `json:"service"`
	Count   int64  `json:"count"`
}

// ServiceEnvCount 柱图旁服务分布的一行：一个（服务，环境）的日志条数；环境与 APM 服务同一取法，空串 = 没报环境
// （旧版 Agent 只按服务分，解出来环境为空串）
type ServiceEnvCount struct {
	Service     string `json:"service"`
	Environment string `json:"environment"`
	Count       int64  `json:"count"`
}

// ServiceErrorCount 一个服务的 ERROR 日志数。服务按（命名空间，服务名，环境）区分，
// 三项与 APM 服务同一取法，主控据此对上同一个服务实体
type ServiceErrorCount struct {
	Namespace string `json:"namespace"`
	Service   string `json:"service"`
	// Environment 日志带的环境；没报环境、或旧版 Agent（不按环境分）为空串，主控按这一轮的服务清单认环境
	Environment string `json:"environment,omitempty"`
	Count       int64  `json:"count"`
	// Minutes 窗口里每一分钟自己的条数，从早到晚，没有的分钟不在里面；旧版 Agent 不带。另外上报（cluster.ServiceMinutes），不随这一行给页面
	Minutes []MinuteCount `json:"-"`
}

// MinuteCount 一分钟里的条数
type MinuteCount struct {
	Start int64 `json:"t"` // 这一分钟从哪一刻起（Unix 秒，集群的钟）
	Count int64 `json:"n"`
}
