package model

// 「AI 应用」页：集群里调用大模型的服务（含 AtlHyper 自己）。数来自链路里按大模型约定记的段，
// 组装、「平时」、错误原因的归类都在后端，前端只按代码出文字。token 只当用量，不折成钱。

// GenAITokenSum 用量（输入含缓存读写的部分，推理是输出的一部分）
type GenAITokenSum struct {
	Input         int64 `json:"input"`
	CacheRead     int64 `json:"cacheRead"`
	CacheCreation int64 `json:"cacheCreation"`
	Output        int64 `json:"output"`
	Reasoning     int64 `json:"reasoning"`
	// Total 输入 + 输出（页面上「用了多少 token」）
	Total int64 `json:"total"`
}

// GenAIUse 一种用途：服务 + 用途。Agent 是 gen_ai.agent.name；没有时用 Entry（这个服务最外层那一段的名字）
type GenAIUse struct {
	Service   string `json:"service"`
	Namespace string `json:"namespace"`
	// Environment 服务的环境（空串 = 没报环境，或旧版 Agent）
	Environment string `json:"environment"`
	Agent       string `json:"agent"`
	Entry       string `json:"entry"`
	// Key 筛选用的用途键（Agent，没有时 Entry）
	Key string `json:"key"`
}

// GenAIReasonCount 一种出错原因出现了几次
type GenAIReasonCount struct {
	Code  string `json:"code"` // 见 GenAIReason*
	Count int    `json:"count"`
}

// 出错原因（按 error.type 与停止原因的枚举值归类，⛔ 不看错误文字）
const (
	GenAIReasonRateLimited   = "rate_limited"
	GenAIReasonAuth          = "auth"
	GenAIReasonTimeout       = "timeout"
	GenAIReasonProviderError = "provider_error"
	GenAIReasonBadRequest    = "bad_request"
	GenAIReasonNetwork       = "network"
	GenAIReasonRefused       = "refused"
	GenAIReasonTruncated     = "truncated"
	GenAIReasonCanceled      = "canceled"
	GenAIReasonTool          = "tool_error"
	GenAIReasonOther         = "other"
)

// GenAIHeaviest 时间范围里用 token 最多的一次调用
type GenAIHeaviest struct {
	Use     GenAIUse `json:"use"`
	Tokens  int64    `json:"tokens"`
	TraceID string   `json:"traceId"`
	SpanID  string   `json:"spanId"`
}

// GenAIUsesSummary 页面顶上的四个数
type GenAIUsesSummary struct {
	Calls    int            `json:"calls"`
	Services int            `json:"services"`
	Uses     int            `json:"uses"`
	Tokens   GenAITokenSum  `json:"tokens"`
	Errors   int            `json:"errors"`
	Heaviest *GenAIHeaviest `json:"heaviest"`
	// P50Ms、P95Ms 一次调用花多久；没有调用时为 nil
	P50Ms *float64 `json:"p50Ms"`
	P95Ms *float64 `json:"p95Ms"`
}

// GenAIBucket 每个时间桶的 token（输入分「来自缓存」与「新的」）
type GenAIBucket struct {
	At        string   `json:"at"` // 桶的起点（RFC 3339）
	CacheRead int64    `json:"cacheRead"`
	InputNew  int64    `json:"inputNew"`
	Output    int64    `json:"output"`
	Calls     int      `json:"calls"`
	Failed    int      `json:"failed"` // 其中没做完的
	P95Ms     *float64 `json:"p95Ms"`  // 这一桶里的调用花多久；没有调用时为 nil
}

// GenAIDailySeries 一种用途最近每天的 token（与 GenAIDaily.Days 一一对应）
type GenAIDailySeries struct {
	Use    GenAIUse `json:"use"`
	Tokens []int64  `json:"tokens"`
}

// GenAIDaily 最近几天每天的 token，按用途分
type GenAIDaily struct {
	Days   []string           `json:"days"` // YYYY-MM-DD（按 TZ 的日历）
	TZ     string             `json:"tz"`   // 按哪个时区切的天（请求带的 tz；缺省 UTC）
	Series []GenAIDailySeries `json:"series"`
}

// GenAIUseItem 「按用途」表的一行
type GenAIUseItem struct {
	Use    GenAIUse `json:"use"`
	Models []string `json:"models"`
	Calls  int      `json:"calls"`
	// CallsSeries 每个时间桶的次数（与 Buckets 对齐）
	CallsSeries   []int   `json:"callsSeries"`
	RoundsAvg     float64 `json:"roundsAvg"`
	TokensPerCall int64   `json:"tokensPerCall"`
	P95Ms         float64 `json:"p95Ms"`
	// ErrorPct 最终没完成的调用占几成（中途工具失败、模型改了再来而完成的不算）
	ErrorPct float64            `json:"errorPct"`
	Reasons  []GenAIReasonCount `json:"reasons"` // 出错原因（多的在前）
	// ToolReturned / ToolErrors 这段时间工具退回给模型的次数、工具真的出错的次数（不算进出错率）
	ToolReturned int `json:"toolReturned"`
	ToolErrors   int `json:"toolErrors"`
	// Last 最近一次调用（点一行去看它的每一步）
	Last GenAICallRef `json:"last"`
}

// GenAICallRef 指向一次调用
type GenAICallRef struct {
	TraceID string `json:"traceId"`
	SpanID  string `json:"spanId"`
	Service string `json:"service"`
}

// GenAIUses GET /api/v2/genai/uses
type GenAIUses struct {
	From          string             `json:"from"`
	To            string             `json:"to"`
	BucketSeconds int                `json:"bucketSeconds"`
	Summary       GenAIUsesSummary   `json:"summary"`
	Buckets       []GenAIBucket      `json:"buckets"`
	Daily         GenAIDaily         `json:"daily"`
	Items         []GenAIUseItem     `json:"items"`
	ErrorReasons  []GenAIReasonCount `json:"errorReasons"`
	// Tools 「按工具」一栏
	Tools GenAITools `json:"tools"`
	// Truncated 调用太多，只统计了最新的一批
	Truncated bool `json:"truncated"`
	// Services / Models 筛选下拉：这段时间调过的服务与用到的模型（次数多的在前，不受筛选影响）
	Services []GenAIFilterOption `json:"services"`
	Models   []GenAIFilterOption `json:"models"`
	// Insight 顶上那句结论（代码 + 参数）
	Insight Insight `json:"insight"`
	// Instrumented 最近 7 天集群里有没有服务上报大模型段；没有时 Reason 为 GenAINoSpans，页面写接入办法
	Instrumented bool   `json:"instrumented"`
	Reason       string `json:"reason"`
}

// GenAINoSpans 没接入的原因：最近 7 天整个集群的链路里都没有按大模型约定记的段
const GenAINoSpans = "no_genai_spans"

// GenAIFilterOption 筛选下拉的一项；服务那一组带命名空间（同名服务在不同命名空间是两项），模型那一组为空串
type GenAIFilterOption struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	// Environment 服务的环境（服务的下拉才有；空串 = 没报环境）
	Environment string `json:"environment"`
	Calls       int    `json:"calls"`
	// DistinguishBy 服务那一组里有同名的时这一项靠什么分开（DistinguishSameNames）；名字唯一、模型那一组为空串
	DistinguishBy string `json:"distinguishBy"`
	// Selected 当前筛的就是这一项（服务那一组与筛选同一种比法，筛选没带命名空间或环境时取第一个对得上的；模型按名字）
	Selected bool `json:"selected"`
}

// GenAIUsesFilter 只看某个命名空间 / 服务 / 模型（空串 = 全部）、某个环境（nil = 全部，指向空串 = 没报环境的）；
// 每天的图没有模型维度，只按命名空间、服务与环境筛
type GenAIUsesFilter struct {
	Namespace string
	Service   string
	Model     string
	Env       *string
}

// GenAICallsFilter 「最近的调用」的筛选（空串 = 全部）：与汇总同一套条件，另可按用途键
type GenAICallsFilter struct {
	Namespace string
	Service   string
	Model     string
	Use       string
	Env       *string
}

// GenAICallItem 「最近的调用」的一行
type GenAICallItem struct {
	TraceID    string        `json:"traceId"`
	SpanID     string        `json:"spanId"`
	Use        GenAIUse      `json:"use"`
	StartedAt  string        `json:"startedAt"`
	DurationMs float64       `json:"durationMs"`
	Rounds     int           `json:"rounds"`
	Tools      int           `json:"tools"`
	Tokens     GenAITokenSum `json:"tokens"`
	Models     []string      `json:"models"`
	Failed     bool          `json:"failed"`
	// Reason 出错时的原因代码；成功时为空串
	Reason string `json:"reason"`
}

// GenAICallList GET /api/v2/genai/calls
type GenAICallList struct {
	Items     []GenAICallItem `json:"items"`
	Truncated bool            `json:"truncated"`
}

// 一步的种类
const (
	GenAIStepAgent = "agent" // 这次调用本身（invoke_agent）
	GenAIStepChat  = "chat"  // 问模型
	GenAIStepTool  = "tool"  // 工具调用
	GenAIStepCall  = "call"  // 其它段（如工具里发出的请求）
)

// GenAIStep 一次调用里的一步（瀑布图的一行）
type GenAIStep struct {
	SpanID     string  `json:"spanId"`
	Depth      int     `json:"depth"`
	Kind       string  `json:"kind"`
	Name       string  `json:"name"`  // 段名；工具为工具名
	Round      int     `json:"round"` // chat：第几轮（从 1 起）；其余为 0
	StartPct   float64 `json:"startPct"`
	WidthPct   float64 `json:"widthPct"`
	DurationMs float64 `json:"durationMs"`
	Model      string  `json:"model"`
	// Tokens chat 那一轮的用量；其余为 null
	Tokens *GenAITokenSum `json:"tokens"`
	// FirstTokenMs chat 那一轮从发出到收到第一块回答（毫秒）；服务没记或不是 chat 为 null
	FirstTokenMs *float64 `json:"firstTokenMs"`
	FinishReason string   `json:"finishReason"`
	Failed       bool     `json:"failed"`
	Reason       string   `json:"reason"`
	// ErrorType 这一步失败时段上的 error.type（低基数的枚举，如 invalid_params、tool_error、timeout）；没失败为空串
	ErrorType string `json:"errorType"`
	// Returned 工具那一步没执行、把原因退回给模型改了再来（设计里的一步，不是工具坏了）
	Returned bool `json:"returned"`
}

// GenAIRoundTokens 每一轮用了多少 token
type GenAIRoundTokens struct {
	Round     int   `json:"round"`
	Tokens    int64 `json:"tokens"`
	CacheRead int64 `json:"cacheRead"`
}

// GenAIUsual 「平时」：同一用途最近 Basis 次调用的中间值（不含这一次）
type GenAIUsual struct {
	Rounds     float64 `json:"rounds"`
	Tokens     int64   `json:"tokens"`
	DurationMs float64 `json:"durationMs"`
	Basis      int     `json:"basis"`
	// RoundsDiff 这一次比平时多问了几轮（少时为负）
	RoundsDiff float64 `json:"roundsDiff"`
	// RoundsVs 和平时比：more / less / same（差不到半轮算 same），页面按它说
	RoundsVs string `json:"roundsVs"`
}

// GenAICall GET /api/v2/genai/calls/{traceId}/{spanId}
type GenAICall struct {
	TraceID        string        `json:"traceId"`
	SpanID         string        `json:"spanId"`
	Use            GenAIUse      `json:"use"`
	StartedAt      string        `json:"startedAt"`
	DurationMs     float64       `json:"durationMs"`
	WaitingModelMs float64       `json:"waitingModelMs"`
	Rounds         int           `json:"rounds"`
	Tools          int           `json:"tools"`
	Tokens         GenAITokenSum `json:"tokens"`
	Models         []string      `json:"models"`
	// Failed 这次调用最终没完成（invoke_agent 段出错；没有时最后一轮问模型出错）；中途工具失败、最终完成的不算
	Failed bool   `json:"failed"`
	Reason string `json:"reason"`
	// ToolReturned / ToolErrors 工具退回给模型的次数、工具真的出错的次数（标在各自那一步上）
	ToolReturned int                `json:"toolReturned"`
	ToolErrors   int                `json:"toolErrors"`
	Steps        []GenAIStep        `json:"steps"`
	PerRound     []GenAIRoundTokens `json:"perRound"`
	// LongestRound 耗时最长的那一轮；没有问模型时为 null
	LongestRound *GenAIStep `json:"longestRound"`
	// Usual 同一用途的平时；之前没有调用时为 null
	Usual *GenAIUsual `json:"usual"`
	// ContentCaptured 服务采集了提示词和回答（false 时不出「显示提示词和回答」）
	ContentCaptured bool `json:"contentCaptured"`
	// StepsTruncated 段太多，只给了前面的一部分
	StepsTruncated bool `json:"stepsTruncated"`
	// IncidentID 这次调用是为哪个事件（AtlHyper 的事件分析、复盘起草）；其余为空串
	IncidentID string `json:"incidentId"`
}

// GenAIContentStep 一轮问模型的内容（原文，服务采集了才有）
type GenAIContentStep struct {
	SpanID             string `json:"spanId"`
	Round              int    `json:"round"`
	SystemInstructions string `json:"systemInstructions"`
	InputMessages      string `json:"inputMessages"`
	OutputMessages     string `json:"outputMessages"`
}

// GenAIContent GET /api/v2/genai/calls/{traceId}/{spanId}/content（要 genai.content.read，记审计）
type GenAIContent struct {
	Captured bool               `json:"captured"`
	Steps    []GenAIContentStep `json:"steps"`
	// Truncated 内容太多，后面几轮没取（每项内容另有字数上限）
	Truncated bool `json:"truncated"`
}
