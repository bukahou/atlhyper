// atlhyper_master_v2/ai/interfaces.go
// AIService 对外接口 + 类型定义
package ai

import (
	"context"
	"encoding/json"
	"time"

	"AtlHyper/atlhyper_master_v2/ai/budget"
	"AtlHyper/atlhyper_master_v2/ai/llm"
	"AtlHyper/atlhyper_master_v2/ai/prompts"
	"AtlHyper/atlhyper_master_v2/ai/toolbase"
	"AtlHyper/atlhyper_master_v2/ai/toolbase/scrub"
	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/command"
)

// MaxToolCallsPerRound 对话与深度分析每轮最多执行的工具调用数（提示词从这里渲染）
const MaxToolCallsPerRound = 5

// PermissionCheck 判断会看到工具结果的人是否拥有某项权限（对话里是调用者本人，深度分析是能看报告的人）
type PermissionCheck = toolkit.PermissionCheck

// AIService AI 服务接口
type AIService interface {
	// CreateConversation 创建对话
	CreateConversation(ctx context.Context, userID int64, clusterID, title string) (*Conversation, error)

	// Chat 发送消息并获取流式响应
	// 返回 ChatChunk channel，通过 SSE 推送给前端
	Chat(ctx context.Context, req *ChatRequest) (<-chan *ChatChunk, error)

	// GetConversations 获取用户对话列表
	GetConversations(ctx context.Context, userID int64, limit, offset int) ([]*Conversation, error)

	// GetMessages 获取对话历史消息（只限会话创建者）；工具结果按看的人现在的权限、保留期裁剪（allow 为 nil 一律裁）
	GetMessages(ctx context.Context, userID, conversationID int64, allow PermissionCheck) ([]*Message, error)

	// DeleteConversation 删除对话及其所有消息
	DeleteConversation(ctx context.Context, userID, conversationID int64) error

	// Tools 工具注册表：启动时由装配方注册（ai/tools），运行中只读
	Tools() *toolkit.Registry

	// SetToolBase 调工具的底座（启动时由装配方注入；不注入 = 对话与分析一个工具也不给）
	SetToolBase(b toolbase.Base)

	// SetRefResolver 回答旁「引用的数据」与「你还可以」的取法（启动时由装配方注入；不注入 = 不出这两块）
	SetRefResolver(r RefResolver)

	// SetErrorGroupNames 步骤里按指纹查一种错误时写这种错误的名字（启动时注入；不注入 = 写指纹的前 8 位）
	SetErrorGroupNames(n ErrorGroupNamer)

	// Analyze 非交互式多轮 Tool Calling 分析（后台执行，无 SSE）
	Analyze(ctx context.Context, req *AnalyzeRequest) (*AnalyzeResult, error)

	// Complete 单轮 LLM 调用（无 Tool，用于 background 摘要等）
	Complete(ctx context.Context, req *CompleteRequest) (*CompleteResult, error)

	// RouteRole 这个用途现在调用会用哪个提供商（与 Complete / Analyze / Chat 调用时同一处判断）：
	// 额度用完而备用提供商可用时用备用（Fallback = true）；额度用完且没有可用的备用为 *BudgetExhaustedError；
	// 没分配提供商为 ErrRoleNotAssigned。自动调查在调用之前用它定「能不能查」，⛔ 不另写一份额度判断
	RouteRole(ctx context.Context, role string) (*RoleRoute, error)
}

// ChatRequest 发送消息请求
type ChatRequest struct {
	ConversationID int64  // 对话 ID
	ClusterID      string // 目标集群
	UserID         int64  // 用户 ID（只能续聊自己的会话）
	Username       string // 用户名（审计里的「谁」）
	Level          int    // 用户现在的等级（审计里的 Role）
	Message        string // 用户消息（与 Alerts 二选一）
	// Alerts 告警分析：用户在告警页选中的告警；用户消息由后端按 Language 拼（提示词属于后端）
	Alerts   []prompts.Alert
	Language string // 用户界面的语言（zh / ja）：告警分析的消息按它拼；提问里没有明说用哪种语言时，回答也用它
	// TimeZone 提问人设备的时区（网关已校验是 IANA 名）：只附在这一次发给模型的消息里，不落库、不进系统提示词；nil = 没给
	TimeZone *time.Location

	// Allow 调用者拥有的权限：工具清单与工具执行都按它过滤；nil = 一律拒绝
	Allow PermissionCheck
}

// RefResolver 回答结束时把工具调用里查过的对象取成「现在的值 + 最近的曲线」，并按规则给按钮（ai/tools 实现）
type RefResolver interface {
	ResolveRefs(ctx context.Context, clusterID string, allow PermissionCheck, refs []toolkit.Ref) model.ChatRefs
}

// ErrorGroupNamer 错误指纹 → 这种错误在步骤里写的名字（errorgroups.Service 满足）；库里没有时 ok = false
type ErrorGroupNamer interface {
	ErrorGroupName(ctx context.Context, clusterID, fingerprint string) (string, bool)
}

// ChatChunk SSE 流式响应块
type ChatChunk struct {
	Type string `json:"type"` // question / text / tool_call / tool_result / figure / refs / notice / done / error
	// Round 第几次调模型（从 1 开始）；text / tool_call / tool_result / notice 都带，前端按它分轮，⛔ 不按文字顺序猜
	Round   int    `json:"round,omitempty"`
	Content string `json:"content,omitempty"` // 文本内容 / 工具结果 / 错误说明（给人看的兜底文案）
	// Code error：错误码（ErrorCodeConfig 或 llm.ErrorKind 的取值），前端按它出文案
	Code string `json:"code,omitempty"`
	// Budget error 且额度用完：哪个用途、哪个周期、什么时候恢复（页面据此写清楚）；别的失败为 nil
	Budget *budget.Exhaustion `json:"budget,omitempty"`
	// CallID 模型给的调用 ID：tool_call 与 tool_result 按它配对（同一轮可能并行调用同名工具）
	CallID string `json:"callId,omitempty"`
	Tool   string `json:"tool,omitempty"`   // tool 名称
	Params string `json:"params,omitempty"` // tool 参数 JSON
	// Target tool_call：这次调用看的是什么对象（从参数取，与调查步骤同一个规则）；参数里没有对象时为空串
	Target  string `json:"target,omitempty"`
	IsError bool   `json:"isError,omitempty"` // tool_result：执行失败
	// ErrorKind tool_result 执行失败时的类别（同 llm.ToolResult.ErrorKind），页面按它写「对象不存在」等
	ErrorKind string `json:"errorKind,omitempty"`
	// Withheld tool_result：这一步没交给 AI（没有执行）的原因、哪一类数据、到资源页哪个对象去看；页面按它出文案
	Withheld *toolbase.Withheld `json:"withheld,omitempty"`
	// Redacted 交给 AI 之前换成占位的疑似凭据处数：tool_result 是这次结果里的，question 是提问的话里的（第一段，换过才发）；没换时不给
	Redacted int `json:"redacted,omitempty"`
	// Narrowed tool_result：结果按共用名单去掉了什么（日志属性、对象字段、系统命名空间的行）；什么也没去掉时不给
	Narrowed *command.Narrowing `json:"narrowed,omitempty"`
	Notice   string             `json:"notice,omitempty"` // notice：代码（NoticeHistoryTrimmed / NoticeToolCallsCapped），文案前端出
	// Figure figure：回答里的一张图（model.Figure 的 JSON），与同 CallID 的 tool_call 对应
	Figure json.RawMessage `json:"figure,omitempty"`
	// Refs refs：回答引用的对象与「你还可以」的按钮（在 done 之前、最终回答之后发）
	Refs  *model.ChatRefs `json:"refs,omitempty"`
	Stats *ChatStats      `json:"stats,omitempty"` // 统计信息（done 时返回）
	// End done：这次回答为什么停（ChatEnds 之一：answered / output_truncated / content_filter / no_answer），页面按码写
	End AnalyzeEnd `json:"end,omitempty"`
	// NotSaved done：这一次的提问或回答有没存进库的（重取历史会缺这一部分）；页面据此保留流里的内容、标明没存上
	NotSaved bool `json:"notSaved,omitempty"`
}

// 流里的提示代码（文案由前端按语言出，⛔ 不以正文文字混进回答）
const (
	NoticeHistoryTrimmed  = "historyTrimmed"  // 历史消息已按轮裁剪以适应模型上下文
	NoticeToolCallsCapped = "toolCallsCapped" // 本轮工具调用超过上限，只执行了前面几个
)

// ChatStats 对话统计信息
type ChatStats struct {
	Rounds         int `json:"rounds"`         // 思考轮次（AI 调用次数）
	TotalToolCalls int `json:"totalToolCalls"` // 总指令数（所有轮次的 Tool 调用总数）
	InputTokens    int `json:"inputTokens"`    // 输入 Token 数
	OutputTokens   int `json:"outputTokens"`   // 输出 Token 数
}

// Conversation 对话
type Conversation struct {
	ID           int64  `json:"id"`
	UserID       int64  `json:"userId"`
	ClusterID    string `json:"clusterId"`
	Title        string `json:"title"`
	MessageCount int    `json:"messageCount"`
	// 累计统计
	TotalInputTokens  int64     `json:"totalInputTokens"`  // 累计输入 Token
	TotalOutputTokens int64     `json:"totalOutputTokens"` // 累计输出 Token
	TotalToolCalls    int       `json:"totalToolCalls"`    // 累计指令数
	CreatedAt         time.Time `json:"createdAt"`
	UpdatedAt         time.Time `json:"updatedAt"`
}

// Message 消息（工具调用与结果是结构化字段，⛔ 不以 JSON 字符串下发让前端再解析）
type Message struct {
	ID             int64  `json:"id"`
	ConversationID int64  `json:"conversationId"`
	Role           string `json:"role"` // user / assistant / tool
	// Content user / assistant 的正文；tool 消息为空（结果在 ToolResult）
	Content string `json:"content"`
	// Redacted user 消息：正文是原话，交给 AI 时其中几处疑似凭据换成了占位；没换时不给
	Redacted   int                `json:"redacted,omitempty"`
	ToolCalls  []MessageToolCall  `json:"toolCalls,omitempty"`  // assistant 发起的工具调用（一条带调用的 assistant 消息 = 一轮）
	ToolResult *MessageToolResult `json:"toolResult,omitempty"` // tool 消息：按 callId 对应到调用
	// Figure tool 消息带的图（show_figure 的结果，当时取的数据，回看时不重新取）
	Figure json.RawMessage `json:"figure,omitempty"`
	// Refs 最终回答引用的对象与按钮（回答结束时取的值，回看时不重新取）
	Refs *model.ChatRefs `json:"refs,omitempty"`
	// End 提问的最终回答为什么停（ChatEnds 的码）；NotSaved 这次提问有别的部分没存上（提问、各轮、工具结果），历史可能不全。
	// 其余消息与改版前存的回答不给
	End       AnalyzeEnd `json:"end,omitempty"`
	NotSaved  bool       `json:"notSaved,omitempty"`
	CreatedAt time.Time  `json:"createdAt"`
}

// MessageToolResult 消息里的一次工具结果：被裁（凭据档没存、权限不够、过了保留期）时内容为空、带原因
type MessageToolResult struct {
	llm.ToolResult
	Withheld *toolbase.Withheld `json:"withheld,omitempty"`
	// Redacted 交给 AI 之前兜底换成占位的疑似凭据处数（原文过了保留期清掉后照给）；类别只进审计与指标
	Redacted int `json:"redacted,omitempty"`
	// Narrowed 结果按共用名单去掉了什么；什么也没去掉时不给
	Narrowed *command.Narrowing `json:"narrowed,omitempty"`
}

// MessageToolCall 消息里的一次工具调用：模型给的调用，加上它看的对象（界面写「查了哪个对象」）
type MessageToolCall struct {
	llm.ToolCall
	Target string `json:"target"`
}

// ==================== Analyze（多轮 Tool Calling）====================

// System 这一次的系统提示词：给了 SystemPromptFor 时按 offered（这一次的工具清单）渲染，否则是 SystemPrompt
func (r *AnalyzeRequest) System(offered func(name string) bool) string {
	if r.SystemPromptFor != nil {
		return r.SystemPromptFor(offered)
	}
	return r.SystemPrompt
}

// AnalyzeRequest 非交互式分析请求
type AnalyzeRequest struct {
	ClusterID string // 目标集群
	Role      string // 角色名（用于预算扣减，如 "analysis"）
	// Agent 链路里的用途（gen_ai.agent.name，见 model_v3/apm 的 GenAIAgent*）；空 = 事件分析
	Agent string
	// IncidentID 为哪个事件（事件分析、复盘起草）；记在这次调用的段上，AI 应用页据此「查看事件」
	IncidentID   string
	SystemPrompt string // 调用方提供的系统提示词
	// SystemPromptFor 系统提示词要按这一次实际提供的工具清单点名时给它（给了就不用 SystemPrompt）：offered 判断某个工具在不在清单上
	SystemPromptFor func(offered func(name string) bool) string
	// Run 这一次调查里各次工具调用共用的东西（读代码的上限、读过的代码）：调用方要在交报告时用到时自己建一份传进来；nil = 新建
	Run        *toolkit.Run
	UserPrompt string        // 调用方构建的用户提示词
	MaxRounds  int           // 最大 Tool 调用轮次（默认 8）
	Timeout    time.Duration // 全局超时（默认 5min）

	// Allow 分析报告读者拥有的权限：工具清单与工具执行都按它过滤；nil = 一律拒绝
	Allow PermissionCheck
	// Channel 深度分析或复盘起草（定敏感上限、留存与审计）；不填拒绝执行
	Channel toolbase.Channel
	// Actor 替谁做：手动发起的人，自动触发为 AtlHyper 自己（审计、指令的下发者）
	Actor toolbase.Actor
	// Via 经由什么（incident:<事件编号>）
	Via string
	// TimeZone 工具返回交给模型时时间换到哪个时区（显示时区，与上下文同一个）；nil = 原样
	TimeZone *time.Location

	// Finish 交报告的工具（只给这次分析用，不进注册表）：模型调用它且参数通过校验即收尾，结果由它的处理函数收下。
	// 为 nil 时按「某轮不调工具」收尾，最终文字在 Response
	Finish *toolkit.Tool
	// ReportParts 交报告之前可以先交的部分（如代码两栏；只给这次分析用，不进注册表，不开 strict）：
	// 与 Finish 一样不经底座、按 Allow 直接调，收下的由各自的处理函数留到交报告时并进报告。
	// 不算取证：收下了不挡同一轮后面的交报告；被退回时挡下（模型还没看到退回的原因）。只能交报告的几轮里不执行
	ReportParts []*toolkit.Tool

	// OnStep 每轮工具执行完调用一次（在分析的 goroutine 里，按轮次先后）；进行中显示已完成的步骤用。nil = 不通知
	OnStep func(AnalyzeStep)
}

// AnalyzeResult 分析结果
type AnalyzeResult struct {
	End       AnalyzeEnd // 为什么停；成败按 EndError 判
	Response  string     // LLM 最终文本输出
	Finished  bool       // 通过交报告的工具收尾（报告在 Finish 的处理函数里）
	ToolCalls int        // 真正执行了几次工具调用
	// RequestedCalls 模型一共提了几次（含超过每轮上限、收尾轮里、交报告成功之后没执行的）
	RequestedCalls int
	InputTokens    int           // 总输入 Token
	OutputTokens   int           // 总输出 Token
	ProviderName   string        // Provider 名称
	Model          string        // 模型名称
	Steps          []AnalyzeStep // 调查步骤记录
	Duration       time.Duration // 分析总耗时（含各轮 LLM 调用与工具执行）
	// ReportRejections 交报告的工具因参数不合格被退回了几次；LastReportIssues 最后一次退回的各处
	ReportRejections int
	LastReportIssues []toolkit.ParamIssue
}

// AnalyzeStep 单轮调查步骤
type AnalyzeStep struct {
	Round     int              `json:"round"`
	Thinking  string           `json:"thinking"`
	ToolCalls []ToolCallRecord `json:"toolCalls"`
}

// ToolCallRecord Tool 调用记录（存进报告的调查步骤）
type ToolCallRecord struct {
	Tool   string `json:"tool"`
	Params string `json:"params"`
	// ResultSummary 结果摘要；凭据档不存（为空，Withheld 说明原因）
	ResultSummary string `json:"resultSummary"`
	// Issues 参数不合格被退回的各处（没退回为空）
	Issues []toolkit.ParamIssue `json:"issues,omitempty"`
	// Access 这次调用要的权限与数据档（读回按它核对当前权限、判保留期）；Label 用法的稳定键
	Access *toolkit.Access `json:"access,omitempty"`
	Label  string          `json:"label"`
	// Withheld 摘要没存的原因（凭据档；过了保留期由清理任务补上）
	Withheld *toolbase.Withheld `json:"withheld,omitempty"`
	// Redactions 交给 AI 之前兜底换掉了几处疑似凭据（只计数）
	Redactions []scrub.Count `json:"redactions,omitempty"`
	// Narrowed 结果按共用名单去掉了什么（只计数）
	Narrowed *command.Narrowing `json:"narrowed,omitempty"`
}

// ==================== Complete（单轮 LLM 调用）====================

// CompleteRequest 单轮 LLM 调用请求（无 Tool）
type CompleteRequest struct {
	Role         string // 角色名（用于角色路由、预算扣减，如 "background"）
	SystemPrompt string
	UserPrompt   string
}

// CompleteResult 单轮 LLM 调用结果
type CompleteResult struct {
	Response     string
	InputTokens  int
	OutputTokens int
	ProviderID   int64         // Provider ID（供调用方记录）
	ProviderName string        // Provider 名称（供调用方日志）
	Model        string        // 模型名称
	Duration     time.Duration // LLM 调用耗时
}
