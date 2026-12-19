// atlhyper_master_v2/model/slo.go
// SLO API 类型定义
package model

import "AtlHyper/atlhyper_master_v2/slo"

// ==================== API 响应类型 ====================

// SLOTargetSpec SLO 目标规格。
// 一个域名一组目标：固定滚动窗口 + 可用率 + P95 延迟。
// 页面上的时间范围切换只影响图表画多长，不改变目标。
type SLOTargetSpec struct {
	Availability float64 `json:"availability"`
	P95Latency   int     `json:"p95Latency"`
	WindowDays   int     `json:"windowDays"`
}

// SLOBudget 错误预算与多窗口燃烧率（判定已在后端完成，前端只渲染）。
// 剩余、允许、已用都按目标窗口（SLOTargetSpec.WindowDays）的请求算，与顶栏的查看窗口无关
type SLOBudget struct {
	RemainingPct   float64              `json:"remainingPct"`
	AllowedEvents  int64                `json:"allowedEvents"`
	ConsumedEvents int64                `json:"consumedEvents"`
	BurnRates      []slo.BurnRateWindow `json:"burnRates"`
	// ExhaustHours 按现在的燃烧率（不长于目标窗口的最长一档）还能撑多少小时；
	// 只有在烧（燃烧率 > 1）且还有剩余时才有，已用完、没在烧、那一档燃烧率没采到时为 null
	ExhaustHours *float64 `json:"exhaustHours"`
}

// SLOMetrics SLO 指标
type SLOMetrics struct {
	Availability   float64 `json:"availability"`
	P95Latency     int     `json:"p95Latency"`
	P99Latency     int     `json:"p99Latency"`
	ErrorRate      float64 `json:"errorRate"`
	RequestsPerSec float64 `json:"requestsPerSec"`
	TotalRequests  int64   `json:"totalRequests"`
	// GoodRequests / BadRequests 把分子分母摆出来。低流量时百分比极具误导性：
	// 10 个请求错 1 个，可用率 90% 看着像事故，其实什么都没发生。
	GoodRequests int64 `json:"goodRequests"`
	BadRequests  int64 `json:"badRequests"`
}

// SLOSummary 各入口按自己的目标窗口达标与否的汇总（与查看窗口无关）：SLO 页顶上的四个数、总览的「N 个入口里 N 个达标」用的是同一份
type SLOSummary struct {
	TotalServices int `json:"totalServices"`
	TotalDomains  int `json:"totalDomains"`
	HealthyCount  int `json:"healthyCount"`
	WarningCount  int `json:"warningCount"`
	CriticalCount int `json:"criticalCount"`
	// AvgAvailability / AvgErrorBudget 判得出达没达标的入口（目标窗口里有请求）的平均；一个都没有时为 null（⛔ 不当成 0%）
	AvgAvailability *float64 `json:"avgAvailability"`
	AvgErrorBudget  *float64 `json:"avgErrorBudget"`
	// TotalRPS 判得出的入口在目标窗口里的每秒请求数之和
	TotalRPS float64 `json:"totalRps"`
	// 新界面的四个数：达标几个（状态 healthy）、一共几个、错误预算剩得最少的入口（剩余百分比）、P95 最慢的入口（毫秒）；没有判得出的入口时后两项为 null
	Passing int `json:"passing"`
	Total   int `json:"total"`
	// Judged 判得出达没达标的入口（目标窗口里有请求）= Total − NoData − NotCollected；Passing 是其中达标的
	Judged int `json:"judged"`
	// NoData 目标窗口里没有请求的入口（状态 unknown：既不算达标也不算没达标）
	NoData int `json:"noData"`
	// NotCollected 这一轮快照里没有目标窗口数据的入口（状态 unknown，不拿别的窗口顶替）
	NotCollected int `json:"notCollected"`
	// WindowDays 各入口的目标窗口（天）都一样时是那个天数；各不相同或没有入口时为 0
	WindowDays     int           `json:"windowDays"`
	TightestBudget *SLOHostValue `json:"tightestBudget"`
	Slowest        *SLOHostValue `json:"slowest"`
}

// ==================== V2 API 响应类型（按真实域名分组）====================

// DomainSLOResponseV2 域名级别的 SLO 响应 (V2)
// 以真实域名为单位，包含该域名下的所有后端服务。
// 达标与否、错误预算、TargetSummary 按目标窗口算（与查看窗口无关）；Summary / Previous 是查看窗口（这段时间）的读数
type DomainSLOResponseV2 struct {
	Domain   string       `json:"domain"`             // 真实域名（如 example.com）
	TLS      bool         `json:"tls"`                // 是否启用 TLS
	Services []ServiceSLO `json:"services"`           // 该域名下的所有后端服务
	Summary  *SLOMetrics  `json:"summary"`            // 查看窗口里的汇总；这段时间没有请求时为 null
	Previous *SLOMetrics  `json:"previous,omitempty"` // 查看窗口的上一周期
	// TargetSummary 目标窗口里的汇总（和目标比的可用性、P95 就是它）；目标窗口里没有请求、或这一轮没采到时为 null
	TargetSummary *SLOMetrics `json:"targetSummary"`
	// TargetWindowCollected 这一轮快照里有没有目标窗口的数据；没有时达标与否、预算都是未知
	TargetWindowCollected bool           `json:"targetWindowCollected"`
	Target                *SLOTargetSpec `json:"target"`           // 该域名的 SLO 目标
	Budget                *SLOBudget     `json:"budget,omitempty"` // 错误预算与燃烧率（目标窗口）
	Status                string         `json:"status"`           // healthy / warning / critical / unknown（按目标窗口）
	// ErrorBudgetRemaining 目标窗口里剩余的错误预算（百分比，超支时为负、下限 -100）；TargetSummary 为 null 时为 null
	ErrorBudgetRemaining *float64 `json:"errorBudgetRemaining"`
	// 状态条（按目标判）：最近 24 小时每小时一格、最近 7 天每 6 小时一格（ClickHouse 只留 7 天）
	Bars24h []slo.Bar `json:"bars24h"`
	Bars7d  []slo.Bar `json:"bars7d"`
	// Coverage 查看窗口的读数（Summary）纳入了哪几个后端；Agent 没带样本情况（旧版）或这一档没采到时为 null（不知道）
	Coverage *SLOBackendCoverage `json:"coverage"`
	// TargetCoverage 目标窗口的读数（TargetSummary、达标与否、预算）纳入了哪几个后端；不知道时为 null
	TargetCoverage *SLOBackendCoverage `json:"targetCoverage"`
	// BurnCoverage 各档燃烧率（Budget.BurnRates）纳入了哪几个后端，按档从短到长；只列知道的档
	BurnCoverage []SLOBackendCoverage `json:"burnCoverage"`
}

// 后端没算进读数的原因（SLOMissingBackend.Reason）
const (
	SLOBackendZeroTraffic = "zero_traffic" // 这段时间有它的样本，请求数没有增加（看到了零流量）
	SLOBackendNoSamples   = "no_samples"   // 这段时间一个样本都没有（没采到）
)

// 读数的口径（SLOBackendCoverage.Basis）
const (
	SLOBasisAllBackends      = "all_backends"      // 应有的后端都看到了（没算进的只是没有请求）：读数就是整个入口的
	SLOBasisObservedBackends = "observed_backends" // 有后端一个样本都没有：读数只是已观测的后端的，⛔ 不能当成整个入口安全
)

// SLOBackendCoverage 一档窗口里入口的读数纳入了几个后端（计算规则不变：按出现的后端合起来算，这里只说明算进了谁）
type SLOBackendCoverage struct {
	Window string `json:"window"` // 1h / 6h / 24h / 3d / 7d
	// Included 这段时间有请求、算进读数的后端个数
	Included int `json:"included"`
	// Expected 入口背后应有的后端个数（路由映射里这个域名的后端，与入口读数合并的是同一组）
	Expected int `json:"expected"`
	// Missing 没算进读数的后端与原因（没有时为空）
	Missing []SLOMissingBackend `json:"missing"`
	// Basis 读数的口径（SLOBasis*）
	Basis string `json:"basis"`
	// Unattributed 这段时间有请求、但不在任何入口路由里的后端个数（归不到域名，不算进任何入口）
	Unattributed int `json:"unattributed"`
}

// SLOMissingBackend 一个没算进读数的后端
type SLOMissingBackend struct {
	ServiceKey string `json:"serviceKey"`
	Reason     string `json:"reason"` // SLOBackend*
}

// SLOHostValue 某个入口的一个数（预算最紧、最慢的入口）
type SLOHostValue struct {
	Host  string  `json:"host"`
	Value float64 `json:"value"`
}

// ServiceSLO 后端服务级别的 SLO 数据（Metrics 的实际数据来源）
type ServiceSLO struct {
	ServiceKey  string      `json:"serviceKey"`         // Traefik service key (namespace-name-port@kubernetes)
	ServiceName string      `json:"serviceName"`        // 服务名称
	ServicePort int         `json:"servicePort"`        // 服务端口
	Namespace   string      `json:"namespace"`          // 命名空间
	Paths       []string    `json:"paths"`              // 使用该服务的路径列表
	IngressName string      `json:"ingressName"`        // IngressRoute/Ingress 名称
	Current     *SLOMetrics `json:"current"`            // 查看窗口里的指标；这段时间没有请求时为 null
	Previous    *SLOMetrics `json:"previous,omitempty"` // 查看窗口的上一周期（用于对比）
	// TargetSummary 目标窗口里的指标（达标与否、预算按它算）；没有请求或没采到时为 null
	TargetSummary *SLOMetrics    `json:"targetSummary"`
	Target        *SLOTargetSpec `json:"target"`           // 该服务的 SLO 目标（就是所在域名的目标）
	Budget        *SLOBudget     `json:"budget,omitempty"` // 错误预算与燃烧率（目标窗口）
	Status        string         `json:"status"`           // healthy / warning / critical / unknown（按目标窗口）
	// ErrorBudget 目标窗口里剩余的错误预算；TargetSummary 为 null 时为 null
	ErrorBudget *float64 `json:"errorBudgetRemaining"`
}

// SLODomainsResponseV2 域名列表响应 (V2)
type SLODomainsResponseV2 struct {
	Domains []DomainSLOResponseV2 `json:"domains"`
	Summary SLOSummary            `json:"summary"`
	// WindowOptions 改目标时可选的滚动窗口天数（与保存时的校验同一份）
	WindowOptions []int `json:"windowOptions"`
	// Window 这次统计用的那一档窗口；WindowNote 顶栏的时间范围对不上时怎么换的（slo.WindowRounded / WindowCustom，对得上为空串）
	Window     string `json:"window"`
	WindowNote string `json:"windowNote"`
}

// SLOWindowOptions 允许的滚动窗口天数（每一项都要有 Agent 预先算好的同样长的一档，见 slomodel.TargetWindow）
var SLOWindowOptions = []int{1, 3, 7}

// SLODomainHistoryItem 域名历史数据项
type SLODomainHistoryItem struct {
	Timestamp    string  `json:"timestamp"`
	Availability float64 `json:"availability"`
	P95Latency   int     `json:"p95Latency"`
	P99Latency   int     `json:"p99Latency"`
	RPS          float64 `json:"rps"`
	ErrorRate    float64 `json:"errorRate"`
	ErrorBudget  float64 `json:"errorBudget"`
}

// SLODomainHistoryResponse 域名的错误预算曲线：每一点的 ErrorBudget 是到那一刻为止、目标窗口里的剩余预算（滚动），最后一点是现在
type SLODomainHistoryResponse struct {
	Host    string                 `json:"host"`
	History []SLODomainHistoryItem `json:"history"`
	// WindowDays 目标窗口（天）：每一点往回看这么长；StepSeconds 一格多长（Agent 预先算好的那一档的格宽），没有点时为 0
	WindowDays  int `json:"windowDays"`
	StepSeconds int `json:"stepSeconds"`
}

// ==================== 5xx 按时间的分布 ====================

// SLODomainErrorsResponse 入口在查看窗口里的 5xx（与 4xx）按时间的分布：格是 Agent 预先算好的那一档的格，
// 个数扣过探测，与表里「目标窗口里的坏请求数」同一个出处（查看窗口就是目标窗口时各格相加等于它）
type SLODomainErrorsResponse struct {
	Host   string `json:"host"`
	Window string `json:"window"` // 查看窗口（1h / 6h / 24h / 3d / 7d）
	// From / To 这段时间的起止（UTC 的 RFC 3339，To 是现在）；StepSeconds 一格多长
	From        string `json:"from"`
	To          string `json:"to"`
	StepSeconds int    `json:"stepSeconds"`
	// Collected 这一档这一轮快照里有没有（没有时格是空的，不是「没有 5xx」）
	Collected bool             `json:"collected"`
	Buckets   []SLOErrorBucket `json:"buckets"`
	Total5xx  int64            `json:"total5xx"`
	Total4xx  int64            `json:"total4xx"`
	Requests  int64            `json:"requests"`
	// Peaks 5xx 最多的几格（最多 3 格，从多到少；没有 5xx 时为空）
	Peaks    []SLOErrorBucket  `json:"peaks"`
	Target   SLOErrorsTarget   `json:"target"`
	Backends []SLOErrorBackend `json:"backends"`
}

// SLOErrorBucket 一格：起止（第一格从整格开头算，最后一格到现在为止）、5xx / 4xx / 请求个数、这一格的 5xx 占这段时间全部 5xx 的百分数
type SLOErrorBucket struct {
	From      string  `json:"from"`
	To        string  `json:"to"`
	Errors5xx int64   `json:"errors5xx"`
	Errors4xx int64   `json:"errors4xx"`
	Requests  int64   `json:"requests"`
	SharePct  float64 `json:"sharePct"`
}

// SLOErrorsTarget 错误预算按的目标窗口：天数、那一档、那段时间的 5xx（表里的坏请求数；这一轮没采到时为 null）、与查看窗口是不是同一段
type SLOErrorsTarget struct {
	WindowDays int    `json:"windowDays"`
	Window     string `json:"window"`
	Bad        *int64 `json:"bad"`
	SameWindow bool   `json:"sameWindow"`
}

// SLOErrorBackend 入口背后的一个服务：K8s 里的名字、这段时间的 5xx、有没有链路数据与链路里的名字（错误页、链路页按它筛）
type SLOErrorBackend struct {
	Namespace    string `json:"namespace"`
	Service      string `json:"service"`
	Errors5xx    int64  `json:"errors5xx"`
	HasTraces    bool   `json:"hasTraces"`
	TraceService string `json:"traceService"`
}

// ==================== 延迟分布 API 类型 ====================

// LatencyBucket 延迟分布桶
type LatencyBucket struct {
	LE    float64 `json:"le"`    // 上界 (ms)；inf 时为最后一个有限边界
	Count int64   `json:"count"` // 该桶内的请求数
	Inf   bool    `json:"inf"`   // 超出最后一个边界的那一桶（排在最后）
}

// MethodBreakdown HTTP 方法分布
type MethodBreakdown struct {
	Method string `json:"method"` // GET, POST, PUT, DELETE, OTHER
	Count  int64  `json:"count"`
}

// StatusCodeBreakdown 状态码分布
type StatusCodeBreakdown struct {
	Code  string `json:"code"` // "2xx", "3xx", "4xx", "5xx"
	Count int64  `json:"count"`
}

// LatencyDistributionResponse 延迟分布响应
type LatencyDistributionResponse struct {
	Domain        string                `json:"domain"`
	TotalRequests int64                 `json:"totalRequests"`
	P50LatencyMs  int                   `json:"p50LatencyMs"`
	P95LatencyMs  int                   `json:"p95LatencyMs"`
	P99LatencyMs  int                   `json:"p99LatencyMs"`
	AvgLatencyMs  int                   `json:"avgLatencyMs"`
	Buckets       []LatencyBucket       `json:"buckets"`
	Methods       []MethodBreakdown     `json:"methods"`
	StatusCodes   []StatusCodeBreakdown `json:"statusCodes"`
	// Backends 这个域名背后各后端服务的请求与 5xx（SLO 按后端服务记，能拆开）；5xx 多的在前
	Backends []SLOBackendErrors `json:"backends"`
}

// SLOBackendErrors 一个后端服务经这个域名的请求与 5xx
type SLOBackendErrors struct {
	Namespace string `json:"namespace"`
	Service   string `json:"service"`
	// PageService 服务页认的名字（同一命名空间）：路由写的 K8s Service 与链路里的服务按对应规则是同一个时是链路名，否则同 Service
	PageService string `json:"pageService"`
	Requests    int64  `json:"requests"`
	Errors5xx   int64  `json:"errors5xx"`
	// SharePct 占这个域名全部 5xx 的百分比（一位小数）；域名没有 5xx 时为 0
	SharePct float64 `json:"sharePct"`
}

// ==================== SLOTarget API 响应类型 ====================

// SLOTargetResponse SLO 目标（API 响应，camelCase）
type SLOTargetResponse struct {
	ID                 int64   `json:"id"`
	ClusterID          string  `json:"clusterId"`
	Host               string  `json:"host"`
	WindowDays         int     `json:"windowDays"`
	AvailabilityTarget float64 `json:"availabilityTarget"`
	P95LatencyTarget   int     `json:"p95LatencyTarget"`
	CreatedAt          string  `json:"createdAt"`
	UpdatedAt          string  `json:"updatedAt"`
}

// ==================== API 请求类型 ====================

// UpdateSLOTargetRequest 更新 SLO 目标请求
type UpdateSLOTargetRequest struct {
	ClusterID          string  `json:"clusterId"`
	Host               string  `json:"host"`
	WindowDays         int     `json:"windowDays"` // 滚动窗口天数，0 = 用默认值
	AvailabilityTarget float64 `json:"availabilityTarget"`
	P95LatencyTarget   int     `json:"p95LatencyTarget"`
}

// ==================== SLO 路由映射 API 响应类型 ====================

// SLORouteMapping SLO 路由映射（Service 层返回类型，不暴露 database 层）
type SLORouteMapping struct {
	Domain      string `json:"domain"`
	PathPrefix  string `json:"pathPrefix"`
	IngressName string `json:"ingressName"`
	Namespace   string `json:"namespace"`
	TLS         bool   `json:"tls"`
	ServiceKey  string `json:"serviceKey"`
	ServiceName string `json:"serviceName"`
	ServicePort int    `json:"servicePort"`
}

// ==================== 服务网格 API 响应类型 ====================
