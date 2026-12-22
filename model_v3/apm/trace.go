// Package apm 定义 APM（分布式追踪）数据模型
//
// 数据源: ClickHouse otel_traces 表
package apm

import (
	"strings"
	"time"

	model_v3 "AtlHyper/model_v3"
)

// SnapshotWindow 快照里的服务统计、拓扑、接口与最近链路覆盖的时间：Agent 按它查，
// Master 据此判断快照能不能当作某段时间的数
const SnapshotWindow = 15 * time.Minute

// ============================================================
// Span — otel_traces 行的领域模型
// ============================================================

// SpanError 从 OTel exception event 提取的结构化错误信息
type SpanError struct {
	Type       string `json:"type"`
	Message    string `json:"message"`
	Stacktrace string `json:"stacktrace,omitempty"`
	// Source 错误证据的来源，排查者需要知道证据是从哪一层拿到的：
	//   span_event     — span 自带的 exception 事件（最强）
	//   log_record     — 同一段的日志记录（TraceId + SpanId 相同、带 exception.*、WARN 及以上）：类型、消息、堆栈
	//   status_message — 只有 span 的状态（StatusMessage）
	//   trace_log      — 同 trace 其他段（或不带 SpanId）的日志回填，只作旁证（gRPC/connect 场景
	//                    span 常常两者皆空，异常详情只在上游的日志属性里）
	Source string `json:"source,omitempty"`
	// SourceService 证据来源日志所属的服务（仅 trace_log）。
	// 可能不同于 span 自身的服务 —— 下游 span 的错误详情往往在上游手里。
	SourceService string `json:"sourceService,omitempty"`
}

// SpanError.Source 取值
const (
	ErrorSourceSpanEvent     = "span_event"
	ErrorSourceLogRecord     = "log_record"
	ErrorSourceStatusMessage = "status_message"
	ErrorSourceTraceLog      = "trace_log"
)

// Span 分布式追踪中的单个操作
type Span struct {
	Timestamp     time.Time `json:"timestamp"`
	TraceId       string    `json:"traceId"`
	SpanId        string    `json:"spanId"`
	ParentSpanId  string    `json:"parentSpanId"`
	SpanName      string    `json:"spanName"`
	SpanKind      string    `json:"spanKind"`
	ServiceName   string    `json:"serviceName"`
	Duration      int64     `json:"duration"`   // 纳秒
	DurationMs    float64   `json:"durationMs"` // 毫秒
	StatusCode    string    `json:"statusCode"`
	StatusMessage string    `json:"statusMessage"`

	// Operation 操作名（与接口统计、错误分组、链路列表同一条规则，见 OperationOf）：调用别人的段写成「方法 + 被调的路径」
	Operation string `json:"operation"`

	HTTP     *SpanHTTP    `json:"http,omitempty"`
	DB       *SpanDB      `json:"db,omitempty"`
	RPC      *SpanRPC     `json:"rpc,omitempty"`
	Peer     *SpanPeer    `json:"peer,omitempty"` // 调用一侧的段：调的是谁
	Resource SpanResource `json:"resource"`
	Events   []SpanEvent  `json:"events"`
	Error    *SpanError   `json:"error,omitempty"`

	// 瀑布图用（LayoutSpans 填）：第几层（根为 0）、从整条链路开始到这一段开始过了多少毫秒
	Depth    int     `json:"depth"`
	OffsetMs float64 `json:"offsetMs"`
}

type SpanHTTP struct {
	Method     string `json:"method"`
	Route      string `json:"route,omitempty"`
	URL        string `json:"url,omitempty"`
	Path       string `json:"path,omitempty"`
	StatusCode int    `json:"statusCode,omitempty"`
	Server     string `json:"server,omitempty"`
	ServerPort int    `json:"serverPort,omitempty"`
}

// SpanPeer 调用一侧的段调的是谁
type SpanPeer struct {
	// Service 被调的服务：这条链路里它下一段所属的服务；下一段不在链路里时取埋点写明的 peer.service
	Service string `json:"service,omitempty"`
	// Address 被调方的主机与端口（server.address:server.port，旧约定 net.peer.*）
	Address string `json:"address,omitempty"`
}

// SpanRPC 远程调用的服务与方法
type SpanRPC struct {
	System  string `json:"system"`
	Service string `json:"service,omitempty"`
	Method  string `json:"method,omitempty"`
}

type SpanDB struct {
	System    string `json:"system"`
	Name      string `json:"name,omitempty"`
	Operation string `json:"operation,omitempty"`
	Table     string `json:"table,omitempty"`
	Statement string `json:"statement,omitempty"`
}

type SpanResource struct {
	ServiceVersion string `json:"serviceVersion,omitempty"`
	InstanceId     string `json:"instanceId,omitempty"`
	PodName        string `json:"podName,omitempty"`
	NodeName       string `json:"nodeName,omitempty"`
	DeploymentName string `json:"deploymentName,omitempty"`
	NamespaceName  string `json:"namespaceName,omitempty"`
	ClusterName    string `json:"clusterName,omitempty"`
}

type SpanEvent struct {
	Timestamp  time.Time         `json:"timestamp"`
	Name       string            `json:"name"`
	Attributes map[string]string `json:"attributes,omitempty"`
}

func (s *Span) IsError() bool  { return s.StatusCode == StatusCodeError }
func (s *Span) IsServer() bool { return s.SpanKind == SpanKindServer }
func (s *Span) IsClient() bool { return s.SpanKind == SpanKindClient }
func (s *Span) IsRoot() bool   { return s.ParentSpanId == "" }

// ============================================================
// TraceSummary — Trace 列表项
// ============================================================

type TraceSummary struct {
	TraceId       string    `json:"traceId"`
	RootService   string    `json:"rootService"`
	RootOperation string    `json:"rootOperation"`
	Services      []string  `json:"services"`
	DurationMs    float64   `json:"durationMs"`
	SpanCount     int       `json:"spanCount"`
	ServiceCount  int       `json:"serviceCount"`
	HasError      bool      `json:"hasError"`
	ErrorType     string    `json:"errorType,omitempty"`
	ErrorMessage  string    `json:"errorMessage,omitempty"`
	Timestamp     time.Time `json:"timestamp"`
}

// ============================================================
// TraceDetail — 完整 Trace（瀑布图）
// ============================================================

type TraceDetail struct {
	TraceId      string  `json:"traceId"`
	DurationMs   float64 `json:"durationMs"`
	ServiceCount int     `json:"serviceCount"`
	SpanCount    int     `json:"spanCount"`
	Spans        []Span  `json:"spans"`
}

// FirstErrorSpan 按顺序第一段出错的（与链路列表的 hasError 同一判法：StatusCode = Error）；没有为 nil
func (d *TraceDetail) FirstErrorSpan() *Span {
	for i := range d.Spans {
		if d.Spans[i].IsError() {
			return &d.Spans[i]
		}
	}
	return nil
}

// GenAIEventPrefix 按旧约定把大模型的提示词与回答记成 span 事件时的名字前缀（gen_ai.content.prompt 等）
const GenAIEventPrefix = "gen_ai."

// DropGenAIEventContent 去掉 gen_ai.* 事件的属性（事件名与时间保留）：提示词与回答只经大模型内容接口给出
// （要 genai.content.read、记审计），链路详情的权限低于它
func (d *TraceDetail) DropGenAIEventContent() {
	for i := range d.Spans {
		for j := range d.Spans[i].Events {
			if strings.HasPrefix(d.Spans[i].Events[j].Name, GenAIEventPrefix) {
				d.Spans[i].Events[j].Attributes = nil
			}
		}
	}
}

// FocusSpanID 详情页默认选中的一段：第一段出错的，没有出错的选第一段（根）；没有段为空串
func (d *TraceDetail) FocusSpanID() string {
	if s := d.FirstErrorSpan(); s != nil {
		return s.SpanId
	}
	if len(d.Spans) > 0 {
		return d.Spans[0].SpanId
	}
	return ""
}

// ============================================================
// APMService — 服务级聚合统计
// ============================================================

type APMService struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	// Environment 环境（deployment.environment.name，旧名 deployment.environment）；空串 = 未标环境。
	// 一行 =（命名空间，服务名，环境）：同一个服务在几个环境里有数据时是几行；旧版 Agent 不分环境
	Environment string `json:"environment,omitempty"`
	// Workload 这个服务的 Pod 所属的 Deployment（采集器 k8sattributes 打的 k8s.deployment.name）；没打时为空
	Workload string `json:"workload,omitempty"`
	// K8s 落点（数据自己带的 k8s.*，与服务的命名空间是两回事）；旧版 Agent 不带
	K8sNamespace string `json:"k8sNamespace,omitempty"` // k8s.namespace.name
	// WorkloadKind / WorkloadName 资源属性标的工作负载（Deployment / StatefulSet / DaemonSet 有哪个用哪个）
	WorkloadKind string `json:"workloadKind,omitempty"`
	WorkloadName string `json:"workloadName,omitempty"`
	// Pod 这个服务的任一个 Pod（k8s.pod.name）：没标工作负载时按 Pod 的所有者认
	Pod           string  `json:"pod,omitempty"`
	SpanCount     int64   `json:"spanCount"`
	ErrorCount    int64   `json:"errorCount"`
	SuccessRate   float64 `json:"successRate"`
	AvgDurationMs float64 `json:"avgDurationMs"`
	P50Ms         float64 `json:"p50Ms"`
	P95Ms         float64 `json:"p95Ms"`
	P99Ms         float64 `json:"p99Ms"`
	RPS           float64 `json:"rps"`
	// LatestSpanUnixNano 窗口里这个服务最新一个服务端 span 的时间（Unix 纳秒）。
	// 两次读到的这个时间相同 = 这期间没有新请求，统计是同一批请求的；旧版 Agent 不带（0）
	LatestSpanUnixNano int64 `json:"latestSpanUnixNano,omitempty"`
	// LatestSlowUnixNano 窗口里这个服务最近一个慢请求（服务端 span 的耗时超过 HighP99LatencyMs）的时间（Unix 纳秒）。
	// 0 = 窗口里没有慢请求，或旧版 Agent 不带；P99 超过同一条线时窗口里一定有慢请求，那时的 0 只能是旧版 Agent
	LatestSlowUnixNano int64 `json:"latestSlowUnixNano,omitempty"`
	// Repeated 接收方自己判定、不随数据传：这一行与上一次收到的是同一批请求（最新 span 时间没往前走）。
	// 照样给页面显示，但不当新读数学基线、推进状态机、进时序
	Repeated bool `json:"-"`
	// NewErrors 接收方自己判定、不随数据传：这一行是新读数，且窗口里的失败数比上一次读到的多。
	// 窗口里的失败只会因为新请求进来而变多（旧的移出只会变少），所以多了 = 两次读数之间至少来了一个新的失败；
	// 旧的移出与新的进来同时发生、数没变时认不出（只会少认，不会多认）。上一次没读到这个服务（主控刚启动、服务刚出现）时不认
	NewErrors bool `json:"-"`
	// SlowRepeated 接收方自己判定、不随数据传：窗口里有慢请求，但最近一个与上一次读到的是同一个（期间没有新的慢请求，
	// 新来的都是快请求，或没有新请求）。旧版 Agent 不带慢请求时间，恒为 false
	SlowRepeated bool `json:"-"`
}

// HighP99LatencyMs 服务 P99 超过这么多毫秒算高延迟（正好等于不算）；一个请求算不算慢用同一条线
// （Agent 查最近一个慢请求的时间，主控判 P99 过线）
const HighP99LatencyMs = 5000

// ServiceRef 一行服务数据是谁：（命名空间，服务名，环境）。用作按行聚合、对行的键（曲线、接口统计、服务清单）；
// AIOps 的服务实体键另由主控拼（环境进实体键之前，同一个命名空间与服务名的几个环境仍是一个实体）
type ServiceRef struct {
	Namespace   string
	Name        string
	Environment string
}

// Ref 这一行的（命名空间，服务名，环境）
func (s *APMService) Ref() ServiceRef {
	return ServiceRef{Namespace: s.Namespace, Name: s.Name, Environment: s.Environment}
}

// FreshServices 去掉与上一次是同一批请求的行（Repeated），其余原样
func FreshServices(rows []APMService) []APMService {
	if len(rows) == 0 {
		return rows
	}
	out := make([]APMService, 0, len(rows))
	for _, r := range rows {
		if !r.Repeated {
			out = append(out, r)
		}
	}
	return out
}

// ServiceWorkloadWindow 「最近见过」的长度：Agent 记这么久没见过的服务名就忘；
// 一个工作负载有几个链路名时，这段时间里见过的优先
const ServiceWorkloadWindow = 7 * 24 * time.Hour

// ServiceWorkload 链路里的一个服务名与采集器给它标的 Deployment（k8s.deployment.name）。
// Agent 记下最近 7 天见过的（启动时查一次 7 天，之后每轮从最近 15 分钟的服务列表补），随快照上报；
// Master 收到快照时补上自己记下的（Deployment 还在就一直记着，Agent 忘了的也在）：
// 服务闲下来、不在最近 15 分钟的服务列表里时，服务名对应规则照样认得出它的工作负载
type ServiceWorkload struct {
	Namespace string `json:"namespace"`
	Service   string `json:"service"`
	// Environment 服务的环境（没报为空串；旧版 Agent 不分环境，也为空串）
	Environment string `json:"environment,omitempty"`
	// K8sNamespace Deployment 所在的 K8s 命名空间（数据带的 k8s.namespace.name）；旧版 Agent 与没带时为空串，按服务的命名空间认
	K8sNamespace string    `json:"k8sNamespace,omitempty"`
	Workload     string    `json:"workload"`
	LastSeen     time.Time `json:"lastSeen"` // 最近一次在链路里见到（UTC）
}

// PlacementNamespace Deployment 所在的 K8s 命名空间：数据带了用它，没带时按服务的命名空间（OTel 的默认取法）
func (w ServiceWorkload) PlacementNamespace() string {
	if w.K8sNamespace != "" {
		return w.K8sNamespace
	}
	return w.Namespace
}

// ============================================================
// OperationStats — 操作级聚合统计（按服务与操作名，操作名规则见 OperationOf）
// ============================================================

// ServiceScope 按服务筛时再按哪个命名空间、哪个环境：Namespace 为空 = 不分命名空间；
// Env 为 nil = 全部环境，指向空串 = 只要没报环境的（未标环境）
type ServiceScope struct {
	Namespace string
	Env       *string
}

// Matches 一行（命名空间，环境）在不在这个范围里。行的命名空间为空（旧版 Agent 不带）时不按命名空间筛
func (s ServiceScope) Matches(namespace, env string) bool {
	if s.Namespace != "" && namespace != "" && namespace != s.Namespace {
		return false
	}
	return s.Env == nil || *s.Env == env
}

// OperationsOf 一个服务（服务名 + 范围）的接口统计。旧版 Agent 的行不带命名空间，按服务名认（与以前一样）
func OperationsOf(ops []OperationStats, service string, scope ServiceScope) []OperationStats {
	var out []OperationStats
	for _, o := range ops {
		if o.ServiceName == service && scope.Matches(o.Namespace, o.Environment) {
			out = append(out, o)
		}
	}
	return out
}

// OperationStats 操作级聚合统计（Kibana 模式：后端 GROUP BY，前端直接展示）
type OperationStats struct {
	ServiceName string `json:"serviceName"`
	// Namespace / Environment 这一行是哪个命名空间、哪个环境里的服务（与 APMService 同一种取法）；旧版 Agent 不带（只按服务名分）
	Namespace     string  `json:"namespace,omitempty"`
	Environment   string  `json:"environment,omitempty"`
	OperationName string  `json:"operationName"` // 操作名（OperationOf）
	SpanCount     int64   `json:"spanCount"`
	ErrorCount    int64   `json:"errorCount"`
	SuccessRate   float64 `json:"successRate"` // 0-1
	AvgDurationMs float64 `json:"avgDurationMs"`
	P50Ms         float64 `json:"p50Ms"`
	P95Ms         float64 `json:"p95Ms"`
	P99Ms         float64 `json:"p99Ms"`
	RPS           float64 `json:"rps"`
}

// ============================================================
// APM 服务拓扑
// ============================================================

type TopologyNode struct {
	// Id 服务节点为 ServiceNodeID（命名空间/名字段，没有环境时就是「命名空间/服务名」）；数据库节点为「种类:库名」
	Id        string `json:"id"`
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	// Environment 服务节点的环境；空串 = 未标环境（旧版 Agent 不带）
	Environment string                `json:"environment,omitempty"`
	Type        string                `json:"type"` // "service", "database", "external"
	RPS         float64               `json:"rps"`
	SuccessRate float64               `json:"successRate"`
	P95Ms       float64               `json:"p95Ms"`
	P99Ms       float64               `json:"p99Ms"`
	Status      model_v3.HealthStatus `json:"status"`
}

type TopologyEdge struct {
	Source    string  `json:"source"`
	Target    string  `json:"target"`
	CallCount int64   `json:"callCount"`
	RPS       float64 `json:"rps"`
	AvgMs     float64 `json:"avgMs"`
	P95Ms     float64 `json:"p95Ms"`     // 下游 span 耗时的 P95
	ErrorRate float64 `json:"errorRate"` // 比率（0-1）
	// TimeSharePct 调用方处理请求的时间里，花在这个下游上的占比（0–100）：下游 span 时长之和 / 调用方服务端 span 时长之和
	TimeSharePct float64 `json:"timeSharePct"`
}

// Topology 服务拓扑。Edges 里服务之间的边由父段 JOIN 子段得出，数取子段（被调方自己记的）；
// 服务调数据库的边取调用一侧的段。CallerEdges 是调用一侧的段按（调用方、对端）的聚合，与 Edges 并存
type Topology struct {
	Nodes []TopologyNode `json:"nodes"`
	Edges []TopologyEdge `json:"edges"`
	// CallerEdges 调用一侧的段（不含数据库调用）按调用方的命名空间、服务名与对端的原始属性分组；对端由主控解析
	CallerEdges []CallerEdge `json:"callerEdges,omitempty"`
	// CallerSide 这一轮取到了调用一侧的聚合。旧版 Agent、或那条查询失败时为 false：服务之间的边只能按被调方的记录算
	CallerSide bool `json:"callerSide,omitempty"`
	// CallerEdgesTruncated 调用一侧的聚合行数到了上限，调用次数少的那些没有取
	CallerEdgesTruncated bool `json:"callerEdgesTruncated,omitempty"`
	// CallerK8s 调用一侧的聚合带了调用方的 K8s 命名空间（CallerEdge.K8sNamespace；为空 = 调用方不在 K8s 里）。
	// 旧版 Agent 为 false：调用方的 K8s 命名空间只能按它的服务命名空间算
	CallerK8s bool `json:"callerK8s,omitempty"`
}

// CallerEdge 调用方（Namespace/Service）记下的、调一个对端的段的统计。
// 对端只记段上的结构化属性（PeerOf 的那几项，新旧名都认），Agent 不把它解析成服务
type CallerEdge struct {
	Namespace string `json:"namespace"`
	Service   string `json:"service"`
	// Environment 调用方的环境；K8sNamespace 调用方的段实际来自哪个 K8s 命名空间（k8s.namespace.name，认短主机名用）。
	// 旧版 Agent 都不带
	Environment  string `json:"environment,omitempty"`
	K8sNamespace string `json:"k8sNamespace,omitempty"`
	// PeerService 埋点写明的被调服务名（peer.service）
	PeerService string `json:"peerService"`
	// PeerHost / PeerPort 被调方的主机与端口：server.address / server.port（旧 net.peer.*），没有时取 url.full（旧 http.url）里的
	PeerHost string `json:"peerHost"`
	PeerPort string `json:"peerPort"`
	Calls    int64  `json:"calls"`
	// Errors 失败的段：标了出错且不是调用方的问题（与服务的错误率同一条规则；连不上、超时都算）
	Errors int64   `json:"errors"`
	RPS    float64 `json:"rps"`
	P95Ms  float64 `json:"p95Ms"`
	// DurationNs 这些段的时长之和（纳秒），合并几组时算平均耗时用
	DurationNs float64 `json:"durationNs"`
	// TimeSharePct 调用方处理请求的时间里花在这一组上的占比（0–100，分母是调用方服务端段的时长之和）；同一个被调方的几组可以相加
	TimeSharePct float64 `json:"timeSharePct"`
}

// ============================================================
// HTTPStats — HTTP 状态码分布统计
// ============================================================

type HTTPStats struct {
	StatusCode int    `json:"statusCode"`
	Method     string `json:"method"`
	Operation  string `json:"operation"`
	Count      int64  `json:"count"`
}

// ============================================================
// DBOperationStats — 数据库操作统计
// ============================================================

type DBOperationStats struct {
	DBSystem  string  `json:"dbSystem"`
	DBName    string  `json:"dbName"`
	Operation string  `json:"operation"`
	Table     string  `json:"table"`
	CallCount int64   `json:"callCount"`
	AvgMs     float64 `json:"avgMs"`
	P99Ms     float64 `json:"p99Ms"`
	ErrorRate float64 `json:"errorRate"` // 比率（0-1）
}

// ============================================================
// TimePoint — 服务时序数据点（ClickHouse 按需聚合）
// ============================================================

type TimePoint struct {
	Timestamp   time.Time `json:"timestamp"`
	RPS         float64   `json:"rps"`
	SuccessRate float64   `json:"successRate"` // 0-1
	AvgMs       float64   `json:"avgMs"`
	P50Ms       float64   `json:"p50Ms"`
	P95Ms       float64   `json:"p95Ms"`
	P99Ms       float64   `json:"p99Ms"`
	ErrorCount  int64     `json:"errorCount"`
}

// ServiceTimeSeries 一个服务按时间桶的统计：每个点是那一桶里的请求（不是滚动窗口），桶长 StepSeconds；
// 每秒请求数按桶在时间窗里实际覆盖的秒数算（头尾两个桶只覆盖一部分）
type ServiceTimeSeries struct {
	Service   string `json:"service"`
	Namespace string `json:"namespace"`
	// Environment 哪个环境的曲线（空串 = 未标环境，或旧版 Agent 不分环境）
	Environment string      `json:"environment,omitempty"`
	StepSeconds int64       `json:"stepSeconds"`
	Points      []TimePoint `json:"points"`
}

// ServicesTimeSeries 各服务的按桶统计（服务列表的迷你曲线；每个点只有 RPS、SuccessRate、P95Ms）。
// Truncated = 行数到了上限，排在后面的服务没有曲线
type ServicesTimeSeries struct {
	StepSeconds int64               `json:"stepSeconds"`
	Truncated   bool                `json:"truncated"`
	Services    []ServiceTimeSeries `json:"services"`
}

// EdgeSeries 调用关系按格的统计（故障链依赖行的历史）：调用方 → 下游服务 / 数据库，每个点是那一格里的调用。
// Edges 里服务之间的由父段 JOIN 子段得出（被调方记的），服务调数据库的取调用一侧的段；
// Callers 是调用一侧的段（不含数据库调用）按（调用方、对端的原始属性）的按格统计，对端由主控解析。
// Truncated = 行数到了上限，排在后面的点没有取到
type EdgeSeries struct {
	StepSeconds int64            `json:"stepSeconds"`
	Truncated   bool             `json:"truncated"`
	Edges       []EdgeTimeSeries `json:"edges"`
	// Callers 旧版 Agent 没有（CallerSide = false）
	Callers []CallerEdgeSeries `json:"callers,omitempty"`
	// CallerSide 这一次取到了调用一侧的按格统计
	CallerSide bool `json:"callerSide,omitempty"`
	// CallerK8s 同 Topology.CallerK8s
	CallerK8s bool `json:"callerK8s,omitempty"`
}

// CallerEdgeSeries 调用方（Namespace/Service）调一个对端（CallerEdge 的那几项原始属性）按格的统计；Calls 是这段时间的调用总数
type CallerEdgeSeries struct {
	Namespace string `json:"namespace"`
	Service   string `json:"service"`
	// Environment / K8sNamespace 同 CallerEdge（旧版 Agent 不带）
	Environment  string      `json:"environment,omitempty"`
	K8sNamespace string      `json:"k8sNamespace,omitempty"`
	PeerService  string      `json:"peerService"`
	PeerHost     string      `json:"peerHost"`
	PeerPort     string      `json:"peerPort"`
	Calls        int64       `json:"calls"`
	Points       []EdgePoint `json:"points"`
}

// EdgeTimeSeries 一条调用关系：Source 为「命名空间/服务」；Target 为「命名空间/服务」或数据库「种类:库名」，Kind 为 service / database；
// Calls 这段时间的调用总数（挑最忙的几条下游用）
type EdgeTimeSeries struct {
	Source string      `json:"source"`
	Target string      `json:"target"`
	Kind   string      `json:"kind"`
	Calls  int64       `json:"calls"`
	Points []EdgePoint `json:"points"`
}

// EdgePoint 一格里的调用次数与耗时的 P95（毫秒；Edges 里服务之间的是被调方的，其余是调用一侧的）
type EdgePoint struct {
	At    time.Time `json:"at"`
	Calls int64     `json:"calls"`
	P95Ms float64   `json:"p95Ms"`
	// Errors 失败的次数（只有调用一侧的按格统计有，规则与 CallerEdge.Errors 相同）
	Errors int64 `json:"errors,omitempty"`
}
