// observe.go 观测模块的跨信号响应模型
package model

// FreshnessStatus 信号的数据新鲜度状态。
//
// 存在的理由：页面上「没有流量」和「采集挂了」都表现为空白，但一个不用管、
// 一个要救火。让用户自己去查 ClickHouse 才能分辨，是观测平台的失职。
type FreshnessStatus string

const (
	// FreshnessLive 数据新鲜
	FreshnessLive FreshnessStatus = "live"
	// FreshnessIdle 超过阈值，但采集链路是好的 —— 就是没有请求；日志另含「链路还在来、但没超过平时最长的空档」（本来就少打日志）
	FreshnessIdle FreshnessStatus = "idle"
	// FreshnessStale 采集异常：连拉取式的 metrics 都停了，或存监控数据的库查不了（不知道最后一条在什么时候的没有 lastDataAt）
	FreshnessStale FreshnessStatus = "stale"
	// FreshnessAbsent 从未有过数据（新集群，或该信号未接入）
	FreshnessAbsent FreshnessStatus = "absent"
	// FreshnessClockSkew 数据时刻比主控现在还晚、超过容许的时钟偏差：来源时钟异常，不算新鲜
	FreshnessClockSkew FreshnessStatus = "clock_skew"
	// FreshnessSilent 日志断流：超过阈值、也超过这个集群日志平时最长的空档没有新日志，而链路还在来（有请求）。
	// 在平时的空档以内（本来就少打日志）、或主控刚启动还没学满一天时不用它，给 idle
	FreshnessSilent FreshnessStatus = "silent"
	// FreshnessNotInstalled 这个集群没有装遥测（采集器与存储）：本来就没有，不是没取到，也不是还没有数据
	FreshnessNotInstalled FreshnessStatus = "not_installed"
)

// SignalFreshnessItem 单个信号的新鲜度
type SignalFreshnessItem struct {
	Signal     string          `json:"signal"`               // metrics / traces / logs / slo / k8s
	LastDataAt string          `json:"lastDataAt,omitempty"` // RFC3339；从未有数据、库查不了又不知道最后一条在什么时候时为空
	LagSeconds int64           `json:"lagSeconds"`
	Status     FreshnessStatus `json:"status"`
	// SilentServices 只在日志一项、且日志整体还在来（live）时给：超过 15 分钟、也超过这个服务平时最长的空档没来日志的服务
	// （主控连续看满 24 小时、认识这个服务满 24 小时才判；本来就少打日志的不算）；没有时不给
	SilentServices []SilentLogService `json:"silentServices,omitempty"`
}

// SilentLogService 日志可能断了的一个服务：最新一条的时刻、平时最长的空档
type SilentLogService struct {
	Service         string `json:"service"`
	LastDataAt      string `json:"lastDataAt"` // RFC 3339，UTC
	UsualGapSeconds int64  `json:"usualGapSeconds"`
}

// FreshnessResponse GET /api/v2/observe/freshness 的响应
type FreshnessResponse struct {
	Signals []SignalFreshnessItem `json:"signals"`
	// CollectorHealthy 采集链路是否健康。以 metrics 为准 —— 它是主动拉取的，
	// 只要节点活着就该有数据；它停了说明链路有问题，而不是没人访问。
	CollectorHealthy bool `json:"collectorHealthy"`
	// Headline 顶栏「实时 · N 秒前」那一项：以 K8s 快照为准（Agent 定时推送，最能说明还连着集群）
	Headline FreshnessHeadline `json:"headline"`
	// EarliestAt 指标、链路、日志都还留着的最早时间（RFC 3339，UTC）。查不到、或比主控现在还晚超过容许的时钟偏差时为 null
	EarliestAt *string `json:"earliestAt"`
	// EarliestReason 更早的为什么没有：Earliest*；EarliestAt 为 null 时为空串
	EarliestReason string `json:"earliestReason"`
	// ClockBehindSeconds 集群的时钟比主控慢几秒（负 = 快）；差不到一分钟时为 null。上面各时刻已经换成主控的钟
	ClockBehindSeconds *int64 `json:"clockBehindSeconds"`
	// Intake 最近一天里有没有丢过数据；null = 采集器没有报（没装遥测、旧版 Station）
	Intake *TelemetryIntake `json:"intake"`
}

// 最早的数据之前为什么没有
const (
	EarliestExpired = "expired" // 过了保留期，删掉了
	EarliestStarted = "started" // 还没到该删的时候：那时还没有数据（刚装好、刚接入）
)

// FreshnessHeadline 顶栏的一项：状态与最后的时间（没有时为 null）
type FreshnessHeadline struct {
	Status FreshnessStatus `json:"status"`
	At     *string         `json:"at"`
}
