package aiops

import (
	"slices"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// SubjectEvidence 这一轮主体的判断依据：只按这一轮新到的证据算出的风险，与主体所依据、这一轮采集断了的来源。
// SubjectRisk.Evidence 为 nil 时这一轮的证据全部是新的（RFinal 就是依据）
type SubjectEvidence struct {
	// FreshRFinal 去掉这一轮没有新证据的那几项（同一批请求再读到的服务统计、没有新的慢请求的 P99、坏的已经停了的窗口统计、沿用或没采到的来源）之后的风险；
	// 抬升类的判断（开立、升级、复发、严重度升档）只认它
	FreshRFinal float64
	// Gaps 主体所依据的来源里这一轮采集断了的（沿用上一份或没采到）；有它时不确认回落（不进恢复观察）
	Gaps []EvidenceGap
	// Relearning 主体是实体键换了写法之前开的事件（服务实体键带上环境之前），新键的基线还在从零学：
	// 学完之前「风险降下来」可能只是基线还判不了，不确认回落（不进恢复观察）；不算采集断了，页面不显示缺口
	Relearning bool
	// LowTraffic 主体的成员里有低流量服务的失败信号（见 IsLowTrafficFailure）时的升级依据；nil = 没有，升级照旧
	LowTraffic *LowTrafficEvidence
}

// LowTrafficEvidence 低流量服务的失败信号撑着的主体，升级（警告 → 事件中）要有开立之后的新依据：
// 开立后又有新的失败、被连带的对象变多（含对外的探测失败，状态机另记），或别的信号自己就够升级
type LowTrafficEvidence struct {
	// OtherRFinal 去掉低流量服务的失败信号之后、只按新证据算的风险（别的信号自己够不够升级）
	OtherRFinal float64
	// NewFailure 这一轮这些低流量服务有新的失败（apm.APMService.NewErrors）
	NewFailure bool
	// Signals 主体的成员里有几条低流量服务的失败信号（一个服务一条）
	Signals int
}

// OnlyOneWeakSignal 主体这一轮只靠一个弱信号撑着：弱信号只有一条，去掉它之后只按新证据算的风险为 0（别的信号一点都没有，
// 依赖图上也没有传过来的）。弱信号现在只有一种：低流量服务的失败（IsLowTrafficFailure）；要加别的种类改这里与 IsLowTrafficFailure 的调用处。
// 开立时这样的事件不自动调查（升级时照常查）
func (r *SubjectRisk) OnlyOneWeakSignal() bool {
	lt := r.LowTrafficBasis()
	return lt != nil && lt.Signals == 1 && lt.OtherRFinal == 0
}

// MetricAPMErrorRate 服务错误率与平时比的那条信号
const MetricAPMErrorRate = "apm_error_rate"

// MetricAPMHighErrorRate 服务错误率超过确定性门槛（请求再少也判，失败要够 MinFailures 个）的那条信号
const MetricAPMHighErrorRate = "apm_high_error_rate"

// HighErrorRatePercent 服务错误率的确定性门槛：超过这么多百分点算高错误率（正好等于不算）；事件页的图上画的也是这条线
const HighErrorRatePercent = 15

// MetricAPMRequests 服务每秒请求数与平时比的那条信号
const MetricAPMRequests = "apm_rps"

// MetricAPMHighP99Latency 服务 P99 超过确定性门槛的那条信号
const MetricAPMHighP99Latency = "apm_high_p99_latency"

// MetricLogErrorSpike 集群错误日志条数过线的指标名
const MetricLogErrorSpike = "log_error_spike"

// IsLowTrafficService 服务这一行是不是低流量：窗口里有请求、但不到 MinServiceRequests 个（错误率与 P99 不进统计的那一档）。
// 不知道请求数（旧版 Agent 不带次数）的不算；应用只送一部分链路的按估计一共几个算，忙的服务不会因为送得少就成了低流量
func IsLowTrafficService(row apm.APMService) bool {
	return row.SpanCount > 0 && row.EstimatedRequests() < MinServiceRequests
}

// IsLowTrafficFailure 一条异常是不是「低流量服务的失败」：错误率超过确定性门槛，而这个服务窗口里的请求不到 MinServiceRequests 个。
// lowTraffic 是这一轮低流量服务的实体键；按信号读自的服务（ReadingKey）认，换到别的实体上的照样认得出
func IsLowTrafficFailure(a *AnomalyResult, lowTraffic map[string]apm.APMService) bool {
	if a == nil || !a.IsAnomaly || a.MetricName != MetricAPMHighErrorRate {
		return false
	}
	_, ok := lowTraffic[a.ReadingKey()]
	return ok
}

// slowestDecidesP99UpTo 窗口里的请求不超过这么多个时，P99 由最慢的那一个参与决定（按位置线性插值），
// 慢一次就能让它在整个窗口里超线；再多时至少要有两个慢请求才超线
const slowestDecidesP99UpTo = 100

// SlowServiceNotNew 服务这一行的 P99 超过确定性门槛，但这一轮没有新的慢请求：请求少的服务慢过一次、之后都快时，
// 窗口的 P99 在那个请求移出之前一直超线，新来的快请求不是「还在慢」的证据。请求多的不按它判；旧版 Agent 不带慢请求时间，也不判
func SlowServiceNotNew(row apm.APMService) bool {
	return row.SlowRepeated && row.P99Ms > apm.HighP99LatencyMs && row.SpanCount <= slowestDecidesP99UpTo
}

// IsServiceLatencyMetric 按服务窗口 P99 判的那两项（确定性门槛与和平时比）
func IsServiceLatencyMetric(metric string) bool {
	return metric == MetricAPMHighP99Latency || metric == MetricAPMP99Latency
}

// IsServiceErrorMetric 按服务窗口错误率判的那两项（确定性门槛与和平时比）
func IsServiceErrorMetric(metric string) bool {
	return metric == MetricAPMHighErrorRate || metric == MetricAPMErrorRate
}

// EvidenceSource 判断所依据的一路数据：K8s 的取采集器类别名（cluster.StaleKind*），OTel 的见下
type EvidenceSource string

// OTel 各路（Agent 的服务列表、日志概要、运行时、节点指标、入口 SLO）
const (
	SourceAPMServices EvidenceSource = cluster.OTelSignalAPMServices
	SourceLogs        EvidenceSource = cluster.OTelSignalLogs
	SourceRuntime     EvidenceSource = cluster.OTelSignalRuntime
	SourceNodeMetrics EvidenceSource = cluster.OTelSignalNodeMetrics
	SourceIngressSLO  EvidenceSource = cluster.OTelSignalIngressSLO
	// SourceNodeReadings 只这一台节点自己的读数断了（那台的 Agent 没了），别的节点照常
	SourceNodeReadings EvidenceSource = "node_readings"
)

// OTelSources OTel 的各路（整份 OTel 没带时它们一起没采到）
var OTelSources = []EvidenceSource{SourceAPMServices, SourceLogs, SourceRuntime, SourceNodeMetrics, SourceIngressSLO}

// EvidenceState 一路数据这一轮怎么没新采到（与 K8s 资源列表的采集情况同一套码）
type EvidenceState string

const (
	EvidenceReused       EvidenceState = cluster.CollectionReused       // 沿用上一份
	EvidenceNotCollected EvidenceState = cluster.CollectionNotCollected // 没采到
)

// EvidenceGap 一路数据这一轮没有新采到：给事件详情与 AI 上下文的「这一项证据不足，最后可信时间是…」
type EvidenceGap struct {
	Source EvidenceSource `json:"source"`
	State  EvidenceState  `json:"state"`
	// LastSuccessAt 这一路最后一次真采到的时刻；不知道为 nil
	LastSuccessAt *time.Time `json:"lastSuccessAt"`
}

// metricSources 指标来自哪一路（没列的指标不归任何一路：按新证据算；aiops 下产出的指标名都要列，见 metric_sources_test.go）
var metricSources = map[string]EvidenceSource{
	"restart_count":            cluster.StaleKindPods,
	"max_container_restarts":   cluster.StaleKindPods,
	"is_running":               cluster.StaleKindPods,
	"not_ready_containers":     cluster.StaleKindPods,
	"container_anomaly":        cluster.StaleKindPods,
	"deployment_impact":        cluster.StaleKindPods,
	"critical_event":           cluster.StaleKindEvents,
	"job_failed":               cluster.StaleKindJobs,
	MetricRolloutStuck:         cluster.StaleKindDeployments,
	MetricNoPods:               cluster.StaleKindPods,
	MetricMemoryFilling:        cluster.StaleKindPods,
	"cpu_usage":                cluster.StaleKindNodes,
	"memory_usage":             cluster.StaleKindNodes,
	"memory_pressure":          cluster.StaleKindNodes,
	"disk_pressure":            cluster.StaleKindNodes,
	"pid_pressure":             cluster.StaleKindNodes,
	MetricNodeDown:             cluster.StaleKindNodes,
	"apm_rps":                  SourceAPMServices,
	MetricAPMErrorRate:         SourceAPMServices,
	MetricAPMP99Latency:        SourceAPMServices,
	MetricAPMHighErrorRate:     SourceAPMServices,
	MetricAPMHighP99Latency:    SourceAPMServices,
	MetricRuntimeGoroutines:    SourceRuntime,
	MetricRuntimeHeapBytes:     SourceRuntime,
	MetricDBPoolSaturated:      SourceRuntime,
	"log_error_count":          SourceLogs,
	"log_warn_count":           SourceLogs,
	"log_error_spike":          SourceLogs,
	"disk_usage":               SourceNodeMetrics,
	"psi_cpu":                  SourceNodeMetrics,
	"psi_memory":               SourceNodeMetrics,
	"psi_io":                   SourceNodeMetrics,
	"error_rate":               SourceIngressSLO,
	MetricSustainedErrorRate:   SourceAPMServices,
	MetricSustainedLatency:     SourceAPMServices,
	MetricSustainedRequestDrop: SourceAPMServices,
	MetricSustainedErrorLogs:   SourceLogs,
	"avg_latency":              SourceIngressSLO,
}

// SourceOfMetric 指标来自哪一路；不认得的为空串
func SourceOfMetric(metric string) EvidenceSource { return metricSources[metric] }

// subjectSources 主体类型（主体键的中间一段）→ 判断它好没好要看的几路：自己的异常来自的几路，
// 加上风险沿依赖传过来的上游（节点 → Pod → 服务 → 入口）：上游没采到时传过来的那一份跟着没了，不能据此认回落
var subjectSources = map[string][]EvidenceSource{
	"deployment":  {cluster.StaleKindPods, cluster.StaleKindEvents, cluster.StaleKindNodes},
	"statefulset": {cluster.StaleKindPods, cluster.StaleKindEvents, cluster.StaleKindNodes},
	"daemonset":   {cluster.StaleKindPods, cluster.StaleKindEvents, cluster.StaleKindNodes},
	"pod":         {cluster.StaleKindPods, cluster.StaleKindEvents, cluster.StaleKindNodes},
	"cronjob":     {cluster.StaleKindPods, cluster.StaleKindJobs, cluster.StaleKindCronJobs, cluster.StaleKindEvents, cluster.StaleKindNodes},
	"job":         {cluster.StaleKindPods, cluster.StaleKindJobs, cluster.StaleKindEvents, cluster.StaleKindNodes},
	"service":     {SourceAPMServices, SourceLogs, SourceRuntime, cluster.StaleKindPods},
	"node":        {cluster.StaleKindNodes, SourceNodeMetrics},
	"ingress":     {SourceIngressSLO, SourceAPMServices, cluster.StaleKindPods},
	"logs":        {SourceLogs},
}

// SubjectSources 判断这个主体好没好要看的几路（按主体类型）；不认得的类型为 nil
func SubjectSources(subjectKey string) []EvidenceSource {
	_, kind, _ := SplitEntityKey(subjectKey)
	return subjectSources[kind]
}

// subjectPresenceSources 主体类型 → 判断「对象还在不在」要看的几路：Pod 归到工作负载要 Pod 列表（Deployment 还要 ReplicaSet）
var subjectPresenceSources = map[string][]EvidenceSource{
	"deployment":  {cluster.StaleKindPods, cluster.StaleKindReplicaSets},
	"statefulset": {cluster.StaleKindPods},
	"daemonset":   {cluster.StaleKindPods},
	"pod":         {cluster.StaleKindPods},
	"cronjob":     {cluster.StaleKindPods, cluster.StaleKindJobs},
	"job":         {cluster.StaleKindPods, cluster.StaleKindJobs},
	"service":     {cluster.StaleKindServices, SourceAPMServices},
	"node":        {cluster.StaleKindNodes},
	"ingress":     {cluster.StaleKindIngresses, SourceIngressSLO},
	"logs":        {SourceLogs},
}

// SubjectPresenceSources 判断这个主体的对象还在不在要看的几路；不认得的类型为 nil
func SubjectPresenceSources(subjectKey string) []EvidenceSource {
	_, kind, _ := SplitEntityKey(subjectKey)
	return subjectPresenceSources[kind]
}

// EvidenceGaps 主体这一轮所依据、采集断了的来源（没带 Evidence 为 nil）
func (r *SubjectRisk) EvidenceGaps() []EvidenceGap {
	if r.Evidence == nil {
		return nil
	}
	return r.Evidence.Gaps
}

// LowTrafficBasis 主体这一轮的低流量升级依据（没有为 nil）
func (r *SubjectRisk) LowTrafficBasis() *LowTrafficEvidence {
	if r.Evidence == nil {
		return nil
	}
	return r.Evidence.LowTraffic
}

// BasisRFinal 抬升类判断所依据的风险：带了 Evidence 时取只按新证据算的，否则就是 RFinal
func (r *SubjectRisk) BasisRFinal() float64 {
	if r.Evidence != nil {
		return r.Evidence.FreshRFinal
	}
	return r.RFinal
}

// ServiceStatsNotNew 这一行服务统计这一轮不是新证据：与上一次是同一批请求（主控收快照时标的 Repeated），
// 或服务列表这一路这一轮是 Agent 沿用的上一份（StaleSignals）。状态机与告警条件按同一个判断暂停「服务统计」那一项
func ServiceStatsNotNew(otel *cluster.OTelSnapshot, row apm.APMService) bool {
	if row.Repeated {
		return true
	}
	return otel != nil && slices.ContainsFunc(otel.StaleSignals, func(k cluster.StaleKind) bool { return k.Kind == cluster.OTelSignalAPMServices })
}
