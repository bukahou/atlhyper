package apm

import "time"

// error_groups.go 错误合并（S4）的查询结果：Agent 按「服务（命名空间、服务名、环境）+ 错误类型 + 出错的操作 + 调的是谁」分组计数，
// Master 据此算指纹与状态。
//
// 错误类型取 span 上异常事件的 exception.type；没有时取同一段日志记录里的；都没有为空串（仍按服务与操作分开）。
// 操作按 OperationOf 的规则（路由模板；调用别人的段为「方法 + 被调的路径」；编号折叠），对端按 PeerOf。
// ⛔ 不按错误信息的文字归并：信息里有编号、地址，按文字归并就得用正则改写信息。

// ErrorGroupScheme 错误分组的分法版本：分组键的规则（OperationOf 的操作名、PeerOf 的对端、类别）改了、
// 同一批错误会算出不同的指纹时加一。Master 按它认出库里按旧分法记下、现在不会再出现的种类。
// 1 = 服务 + 类型 + 操作；2 = 调用别人的段加对端、操作名折叠编号；3 = 加类别（调用方的问题）；
// 4 = 加命名空间与环境（第 3 版的指纹仍能按分组键算出来，作「旧指纹」接上之前记下的）；
// 5 = 错误类型在 span 事件没有时取同一段日志记录里的（以前异常类型为空的那一种按它分成几种；指纹的算法不变，
// 只有类型来自日志的几种是新的，ErrorGroupStat.TypeFromLogs 认出它们拆之前是哪一种）
const ErrorGroupScheme = 5

// ErrorGroupEventTypeScheme 错误类型只认 span 事件的那一版（查询带 EventTypesOnly 时结果按它分）
const ErrorGroupEventTypeScheme = 4

// ErrorGroupLegacyScheme 还能按现在的分组键算出指纹的那一版（去掉命名空间与环境就是它）
const ErrorGroupLegacyScheme = 3

// ErrorGroupKey 同一种错误
type ErrorGroupKey struct {
	Service string `json:"service"`
	// Namespace 服务的命名空间（与服务列表同一个取法）；Environment 服务的环境（没报为空串）。
	// 第 3 版之前的 Agent 不按这两项分组：命名空间是这一种里随手取的一个，环境为空
	Namespace   string `json:"namespace"`
	Environment string `json:"environment,omitempty"`
	ErrorType   string `json:"errorType"` // 空串 = 这些出错的 span 没有异常事件、同一段日志记录里也没有异常类型
	Operation   string `json:"operation"` // 出错的操作（OperationOf）
	// Peer 出错的是调用别人的那一段时：调的是谁（PeerOf，被调方的主机等）；收请求一侧的段为空串
	Peer string `json:"peer,omitempty"`
	// Class 错误的类别：ErrorClassClient = 调用方的问题；空串 = 服务端的（5xx、超时、连不上、异常等）
	Class string `json:"class,omitempty"`
}

// ErrorClassClient 调用方的问题：按 OpenTelemetry 的约定，调用一侧把对方回的 4xx 标成出错（对调用方而言没成功），
// 这不等于被调的服务坏了。归到这一类的：
//   - HTTP 状态码 400–499
//   - gRPC 状态码是调用方的问题的那几种（ClientGRPCStatusCodes）
//   - AtlHyper 的 AI 调工具时被退回给模型重来的（ToolReturnedErrorTypes，按 error.type）
const ErrorClassClient = "client"

// ClientGRPCStatusCodes 调用方的问题的 gRPC 状态码：参数不对、找不到、已存在、没权限、前提不满足、越界、没认证
var ClientGRPCStatusCodes = []int{3, 5, 6, 7, 9, 11, 16}

// GRPCStatusNames gRPC 状态码的数字与名字（现行约定的 rpc.status_code 写名字，旧约定 rpc.grpc.status_code 写数字，
// Connect 的 rpc.connect_rpc.error_code 写小写的名字）
var GRPCStatusNames = map[int]string{
	0: "OK", 1: "CANCELLED", 2: "UNKNOWN", 3: "INVALID_ARGUMENT", 4: "DEADLINE_EXCEEDED", 5: "NOT_FOUND",
	6: "ALREADY_EXISTS", 7: "PERMISSION_DENIED", 8: "RESOURCE_EXHAUSTED", 9: "FAILED_PRECONDITION", 10: "ABORTED",
	11: "OUT_OF_RANGE", 12: "UNIMPLEMENTED", 13: "INTERNAL", 14: "UNAVAILABLE", 15: "DATA_LOSS", 16: "UNAUTHENTICATED",
}

// ClientGRPCStatusNameList ClientGRPCStatusCodes 的名字（大写，按码的顺序）
func ClientGRPCStatusNameList() []string {
	out := make([]string, len(ClientGRPCStatusCodes))
	for i, c := range ClientGRPCStatusCodes {
		out[i] = GRPCStatusNames[c]
	}
	return out
}

// 工具调用失败的类别（execute_tool 段的 error.type；AtlHyper 自己记链路时写的值）
const (
	ToolErrorUnknownTool      = "unknown_tool"
	ToolErrorPermissionDenied = "permission_denied"
	ToolErrorInvalidParams    = "invalid_params"
	ToolErrorNotFound         = "not_found"
	// ToolErrorWithheld 这类数据不交给 AI（档超过通道的上限）：没有执行，把替代办法退回给模型
	ToolErrorWithheld = "withheld"
	ToolErrorOther    = "tool_error"
)

// ToolReturnedErrorTypes 工具没有执行、把原因退回给模型让它改了再来的几种：设计里的一步，不是工具坏了
var ToolReturnedErrorTypes = []string{ToolErrorUnknownTool, ToolErrorPermissionDenied, ToolErrorInvalidParams, ToolErrorNotFound, ToolErrorWithheld}

// ErrorSample 一次出错（样例）
type ErrorSample struct {
	TraceID    string    `json:"traceId"`
	SpanID     string    `json:"spanId"`
	Timestamp  time.Time `json:"timestamp"`
	DurationMs float64   `json:"durationMs"`
	Pod        string    `json:"pod"`
	// Message 异常的 exception.message（span 事件的；没有异常事件时取同一段日志记录的）；都没有时取 span 的状态信息（原文，只用于显示）
	Message string `json:"message"`
	// StatusCode 这一段的 HTTP 状态码；没有为 0
	StatusCode int `json:"statusCode,omitempty"`
	// RootService / RootOperation 这次请求的根（链路里父段不在这条链路里的那一段，与链路详情同一个判法）；
	// 只在查单个分组时给，查不到时为空串
	RootService   string `json:"rootService,omitempty"`
	RootOperation string `json:"rootOperation,omitempty"`
	// Stacktrace 异常的 exception.stacktrace（原文，span 事件的；没有时取同一段日志记录的）；没有为空串
	Stacktrace string `json:"stacktrace"`
	// Source 异常来自哪里：ErrorSourceSpanEvent / ErrorSourceLogRecord / ErrorSourceStatusMessage（只有状态）；旧版 Agent 不给，为空串
	Source string `json:"source,omitempty"`
	// CodeFile / CodeLine 同一段日志记录上的源码位置（AttrCodeFilePath、AttrCodeLineNumber）；没有为空串 / 0
	CodeFile string `json:"codeFile,omitempty"`
	CodeLine int    `json:"codeLine,omitempty"`
	// CodeFunction 同一段日志记录上的函数全限定名（AttrCodeFunctionName；旧约定拼上 code.namespace）
	CodeFunction string `json:"codeFunction,omitempty"`
	// SpanCodeFile / SpanCodeLine / SpanCodeFunction 出错那一段自己的 code.*（埋点或应用在段上带的）
	SpanCodeFile     string `json:"spanCodeFile,omitempty"`
	SpanCodeLine     int    `json:"spanCodeLine,omitempty"`
	SpanCodeFunction string `json:"spanCodeFunction,omitempty"`
	// Route 出错那一段的 http.route（收请求一侧的路由模板）；没有为空串
	Route string `json:"route,omitempty"`
	// Version 出错那一段所在服务的 service.version（资源属性）；没有为空串
	Version string `json:"version,omitempty"`
	// 旧版 Agent 不给上面六项（为空串 / 0）
}

// ErrorDimension 出错的 span 在某个维度上的分布（只在查单个分组时给）
type ErrorDimension struct {
	Field string `json:"field"` // ErrorDimPod / ErrorDimVersion / ErrorDimNode
	Value string `json:"value"`
	Count int64  `json:"count"`
}

// 分布的维度
const (
	ErrorDimPod     = "pod"
	ErrorDimVersion = "version"
	ErrorDimNode    = "node"
)

// ErrorGroupStat 一种错误在窗口内的统计
type ErrorGroupStat struct {
	ErrorGroupKey
	Count   int64     `json:"count"`
	Traces  int64     `json:"traces"` // 涉及的请求（不同的 TraceId）
	FirstAt time.Time `json:"firstAt"`
	LastAt  time.Time `json:"lastAt"`
	// StatusCode 这一种里最常见的 HTTP 状态码；都没有为 0
	StatusCode int `json:"statusCode,omitempty"`
	// Method 出错那一段的 HTTP 方法（没有为空串）：调用别人的段对没有 traces.read 的人隐去路径时，只留方法
	Method string `json:"method,omitempty"`
	// TypeFromLogs 其中错误类型来自同一段日志记录的次数（span 事件没有类型）：这些在第 4 版的分法里归在异常类型为空的那一种。
	// 旧版 Agent 不给，为 0
	TypeFromLogs int64 `json:"typeFromLogs,omitempty"`
	// Buckets 按 StepSeconds 分桶的次数（从 ErrorGroupsResult.From 起）；不要曲线时为空
	Buckets []int64       `json:"buckets,omitempty"`
	Samples []ErrorSample `json:"samples"`
}

// ErrorGroupBaseline 过去几天「同一时段」的次数之和
type ErrorGroupBaseline struct {
	ErrorGroupKey
	Count int64 `json:"count"`
}

// ErrorGroupsResult query_traces / error_groups 的结果
type ErrorGroupsResult struct {
	From        time.Time        `json:"from"` // 已按 StepSeconds 向下取整
	To          time.Time        `json:"to"`
	StepSeconds int              `json:"stepSeconds"`
	Groups      []ErrorGroupStat `json:"groups"`
	// Truncated 分组超过上限时只给了次数最多的那些
	Truncated bool `json:"truncated"`
	// Baseline 过去 BaselineDays 天同一时段的次数（没要时为空）
	BaselineDays int                  `json:"baselineDays"`
	Baseline     []ErrorGroupBaseline `json:"baseline"`
	// ServiceRequests 各服务（按服务名）在窗口内的入口请求数（Server span 数）；旧版主控用
	ServiceRequests map[string]int64 `json:"serviceRequests"`
	// ServiceEnvRequests 同上，按（命名空间，服务名，环境）分开，算影响的请求占比；旧版 Agent 不给（为 nil）
	ServiceEnvRequests []ServiceRequestCount `json:"serviceEnvRequests,omitempty"`
	// Dimensions 只查单个分组时给：出错的 span 在 Pod / 版本 / 节点上的分布
	Dimensions []ErrorDimension `json:"dimensions"`
	// Scheme 这份结果按哪一版分法分的组（ErrorGroupScheme）；旧版 Agent 不给，为 0
	Scheme int `json:"scheme,omitempty"`
}

// ServiceRequestCount 一个服务（命名空间，服务名，环境）在窗口内的入口请求数
type ServiceRequestCount struct {
	Namespace   string `json:"namespace"`
	Service     string `json:"service"`
	Environment string `json:"environment,omitempty"`
	Count       int64  `json:"count"`
}
