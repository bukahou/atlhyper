package apm

import (
	"slices"
	"time"
)

// Agent 按大模型约定从链路里查出来的原始数（Master 组装成页面要的样子）

// GenAITokens 用量：输入含缓存读与缓存写的部分，推理是输出里的一部分
type GenAITokens struct {
	Input         int64 `json:"input"`
	Output        int64 `json:"output"`
	CacheRead     int64 `json:"cacheRead"`
	CacheCreation int64 `json:"cacheCreation"`
	Reasoning     int64 `json:"reasoning"`
}

// Add 累加（只加问模型那几段上的数，调用方负责不把外层 invoke_agent 也加进来）
func (t *GenAITokens) Add(o GenAITokens) {
	t.Input += o.Input
	t.Output += o.Output
	t.CacheRead += o.CacheRead
	t.CacheCreation += o.CacheCreation
	t.Reasoning += o.Reasoning
}

// Total 输入 + 输出
func (t GenAITokens) Total() int64 { return t.Input + t.Output }

// GenAICallRow 一次调用：同一条链路里同一个服务调模型的那几段合在一起
type GenAICallRow struct {
	TraceID string `json:"traceId"`
	// SpanID 代表这次调用的那一段：有 invoke_agent 时是它，没有时是第一轮问模型的那一段
	SpanID    string `json:"spanId"`
	Service   string `json:"service"`
	Namespace string `json:"namespace"`
	// Environment 服务的环境（没报、或旧版 Agent 为空串）
	Environment string `json:"environment,omitempty"`
	// Agent gen_ai.agent.name；没有时为空串
	Agent string `json:"agent"`
	// EntrySpan 这个服务在这条链路里最早的那一段的名字（没有 Agent 时当用途）
	EntrySpan      string      `json:"entrySpan"`
	StartedAt      time.Time   `json:"startedAt"`
	DurationMs     float64     `json:"durationMs"`
	WaitingModelMs float64     `json:"waitingModelMs"` // 问模型的那几段加起来
	Rounds         int         `json:"rounds"`         // 问了模型几次
	Tools          int         `json:"tools"`          // 调了几次工具
	Tokens         GenAITokens `json:"tokens"`
	Models         []string    `json:"models"`
	// ErrorTypes 出错的段（工具调用除外）上的 error.type（去重）
	ErrorTypes []string `json:"errorTypes"`
	// FinishReasons 各轮的停止原因（去重）
	FinishReasons []string `json:"finishReasons"`
	// Failed 这次调用最终没完成：有 invoke_agent 段时看它，没有时看最后一轮问模型的那一段（见 CallFailed）。
	// 中途某次工具调用失败、模型改了再来而最终完成的，不算
	Failed bool `json:"failed"`
	// ToolReturned 工具没执行、把原因退回给模型的次数（ToolReturnedErrorTypes：设计里的一步）
	ToolReturned int `json:"toolReturned"`
	// ToolErrors 工具真的出错的次数（其余 error.type）
	ToolErrors int `json:"toolErrors"`
	// ToolUses 这次调用里各个工具的明细（按第一次用到的先后）；没调过工具为空列表，旧版 Agent 不带时为 nil（不知道，不是没调过）
	ToolUses []GenAIToolUse `json:"toolUses"`
}

// GenAIToolUse 一次调用里同一个工具的几次：次数 = 耗时的个数
type GenAIToolUse struct {
	Name        string         `json:"name"`
	DurationsMs []float64      `json:"durationsMs"`
	Errors      map[string]int `json:"errors,omitempty"` // error.type → 几次
	// ResultChars / Sized 记下了结果大小的几次合计多少字符、是几次；没记的（失败的、别的服务、旧版主控）不算
	ResultChars int64 `json:"resultChars,omitempty"`
	Sized       int   `json:"sized,omitempty"`
}

// CallFailed 一次调用最终有没有完成：有 invoke_agent 段时按它（这次调用本身）的结果；没有时按最后一轮问模型的结果
func CallFailed(agents, agentsFailed int, lastInferenceFailed bool) bool {
	if agents > 0 {
		return agentsFailed > 0
	}
	return lastInferenceFailed
}

// IsToolReturned 工具调用失败的类别是不是「退回给模型」（ToolReturnedErrorTypes）
func IsToolReturned(errorType string) bool {
	return slices.Contains(ToolReturnedErrorTypes, errorType)
}

// GenAICallList 时间范围里的调用（新的在前）
type GenAICallList struct {
	Calls []GenAICallRow `json:"calls"`
	// Truncated 超过条数上限，只给了最新的一批
	Truncated bool `json:"truncated"`
}

// GenAIDailyUsage 每天每个用途的用量（按 UTC 日期）
type GenAIDailyUsage struct {
	Day       time.Time `json:"day"`
	Service   string    `json:"service"`
	Namespace string    `json:"namespace"`
	// Environment 服务的环境（没报、或旧版 Agent 为空串）
	Environment string `json:"environment,omitempty"`
	Agent       string `json:"agent"`
	EntrySpan   string `json:"entrySpan"`
	Calls       int    `json:"calls"`
	Tokens      int64  `json:"tokens"`
	// Last 这一天里最后一次调用；旧版 Station 不带时为 nil
	Last *GenAILastCall `json:"last,omitempty"`
}

// GenAILastCall 一次调用：什么时候开始的、是哪一段
type GenAILastCall struct {
	At      time.Time `json:"at"`
	TraceID string    `json:"traceId"`
	SpanID  string    `json:"spanId"`
}

// GenAISpan 一次调用里的一段（同一个服务在这条链路里的段）
type GenAISpan struct {
	SpanID        string      `json:"spanId"`
	ParentSpanID  string      `json:"parentSpanId"`
	Name          string      `json:"name"`
	Operation     string      `json:"operation"` // gen_ai.operation.name；不是大模型约定的段为空串
	StartedAt     time.Time   `json:"startedAt"`
	DurationMs    float64     `json:"durationMs"`
	Agent         string      `json:"agent"`
	Model         string      `json:"model"`
	Tokens        GenAITokens `json:"tokens"`
	FinishReasons []string    `json:"finishReasons"`
	ToolName      string      `json:"toolName"`
	ErrorType     string      `json:"errorType"`
	Failed        bool        `json:"failed"`
	// IncidentID 事件分析 / 复盘起草的 invoke_agent 段上记的事件编号；其余为空串
	IncidentID string `json:"incidentId,omitempty"`
	// FirstChunkMs 问模型的段：从开始到收到第一块回答（毫秒）；没记时为 nil
	FirstChunkMs *float64 `json:"firstChunkMs,omitempty"`
	// 内容（只有查内容的子动作才填；服务没采集时为空串）
	InputMessages      string `json:"inputMessages,omitempty"`
	OutputMessages     string `json:"outputMessages,omitempty"`
	SystemInstructions string `json:"systemInstructions,omitempty"`
}

// GenAICallSpans 一次调用的每一段（按开始时间排好）
type GenAICallSpans struct {
	TraceID   string `json:"traceId"`
	Service   string `json:"service"`
	Namespace string `json:"namespace"`
	// Environment 服务的环境（没报、或旧版 Agent 为空串）
	Environment string      `json:"environment,omitempty"`
	Spans       []GenAISpan `json:"spans"`
	// ContentCaptured 这次调用有没有采集提示词和回答（任一段带内容属性即为 true）
	ContentCaptured bool `json:"contentCaptured"`
	// ContentTruncated 内容合计超过上限，后面几段没带内容（只有查内容的子动作会是 true）
	ContentTruncated bool `json:"contentTruncated,omitempty"`
}
