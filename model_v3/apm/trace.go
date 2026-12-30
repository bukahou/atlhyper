// Package apm 定义 APM（分布式追踪）数据模型
//
// 数据源: ClickHouse otel_traces 表
package apm

import (
	"strings"
	"time"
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
	// ServiceNamespace、Environment 服务自己写的命名空间与环境（与服务列表同一个取法）；没写、旧版 Station 为空
	ServiceNamespace string `json:"serviceNamespace,omitempty"`
	Environment      string `json:"environment,omitempty"`
	ClusterName      string `json:"clusterName,omitempty"`
	// MachineName 跑在哪台外面的机器上；集群里的为空
	MachineName string `json:"machineName,omitempty"`
}

// Namespace 服务所在的命名空间：自己写了的用它，没写的按 K8s 命名空间（与服务列表同一个取法）
func (r SpanResource) Namespace() string {
	if r.ServiceNamespace != "" {
		return r.ServiceNamespace
	}
	return r.NamespaceName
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
	TraceId       string   `json:"traceId"`
	RootService   string   `json:"rootService"`
	RootOperation string   `json:"rootOperation"`
	Services      []string `json:"services"`
	DurationMs    float64  `json:"durationMs"`
	SpanCount     int      `json:"spanCount"`
	ServiceCount  int      `json:"serviceCount"`
	HasError      bool     `json:"hasError"`
	// ErrorClass 出错的那几段全是调用方的问题（4xx、AI 调工具被退回重来的）时为 ErrorClassClient；
	// 空串 = 有服务端的错、没有出错，或旧版 Agent 不带
	ErrorClass   string    `json:"errorClass,omitempty"`
	ErrorType    string    `json:"errorType,omitempty"`
	ErrorMessage string    `json:"errorMessage,omitempty"`
	Timestamp    time.Time `json:"timestamp"`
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
