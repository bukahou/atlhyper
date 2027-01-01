// atlhyper_master_v2/ai/llm/interfaces.go
// LLM 抽象层接口定义
package llm

import (
	"context"
	"crypto/rand"
	"encoding/json"
)

// LLMClient LLM 客户端接口
// 所有 LLM 提供商（Gemini, OpenAI 等）实现此接口
type LLMClient interface {
	// ChatStream 发送流式对话请求
	// 返回 Chunk channel，调用方通过 range 读取流式响应
	// channel 关闭表示响应结束
	ChatStream(ctx context.Context, req *Request) (<-chan *Chunk, error)

	// Close 关闭客户端，释放资源
	Close() error
}

// Request 对话请求
type Request struct {
	SystemPrompt string // 系统提示词
	// Messages 历史消息。契约：从用户消息开始，工具调用与结果成对，调用 ID 不重复（调用方保证：库里读回的历史过 RepairHistory，
	// 工具循环给每个调用都配上结果）；适配层只管换成各家的格式，⛔ 不各自再修
	Messages []Message
	Tools    []ToolDefinition // Function Calling 定义
	// ToolChoice 这一轮对调用工具的要求；零值 = 模型自己决定
	ToolChoice ToolChoice
	// Thinking 这次调用要多强的思考（调用方按用途定）；零值 = 厂商 / 型号的默认。
	// 各适配层自己决定怎么表达；没有对应概念、或这个型号没登记接受的，按默认发（不报错）
	Thinking ThinkingLevel
}

// ThinkingLevel 思考强度（通用层只表达用途要多强，厂商的参数名与取值留在适配层）
type ThinkingLevel string

const (
	ThinkingDefault ThinkingLevel = ""        // 厂商 / 型号的默认
	ThinkingMinimal ThinkingLevel = "minimal" // 最低一档：看着给好的材料写一段这类简单活（事件摘要）
)

// ToolChoice 一轮对调用工具的要求。工具清单每轮照发（多轮工具往来中换清单会让之前各轮的思考块失效），只用它收窄这一轮能调什么。
//
// 契约：
//   - ToolChoiceNone：这一轮不许调工具；
//   - ToolChoiceRequired：这一轮只能调 Name（必须在 Tools 里），最多一次。厂商（或这个型号）能强制时适配层强制；
//     不能强制时按「自动」发、尽量限成一次只调一个，由提示词说明要求；
//   - 不论适配层能不能强制，调用方在这一轮都只执行 Name，别的调用不执行。
type ToolChoice struct {
	Mode ToolChoiceMode
	Name string // Mode = ToolChoiceRequired 时：只能调的那个工具
}

// ToolChoiceMode 工具要求的种类
type ToolChoiceMode string

const (
	ToolChoiceAuto     ToolChoiceMode = ""         // 模型自己决定调不调、调哪个
	ToolChoiceNone     ToolChoiceMode = "none"     // 不许调工具
	ToolChoiceRequired ToolChoiceMode = "required" // 只能调 Name 这一个
)

// RequireTool 这一轮只能调 name
func RequireTool(name string) ToolChoice {
	return ToolChoice{Mode: ToolChoiceRequired, Name: name}
}

// Message 消息
type Message struct {
	Role       string      // user / assistant / tool
	Content    string      // 文本内容
	ToolCalls  []ToolCall  // assistant 发起的 tool calls
	ToolResult *ToolResult // tool 执行结果（role=tool 时使用）

	// ProviderTurn 提供商原样回放用的整轮回答（assistant 消息；来自同一请求内上一轮的 Chunk.ProviderTurn）。
	// 例如 Claude 的思考块带签名，工具往来时必须原样发回；认得它的提供商原样发送，其他提供商忽略。不落库。
	ProviderTurn any
}

// ToolCall LLM 发起的工具调用（落库与前端读取的 JSON 形态由这里的标签定；读旧数据时字段名大小写不敏感）
type ToolCall struct {
	ID     string `json:"id"`     // 调用 ID：同一个对话里不重复（厂商不给时由适配层编，见 NewToolCallID）
	Name   string `json:"name"`   // 函数名
	Params string `json:"params"` // JSON 参数
}

// NewToolCallID 给不带调用 ID 的厂商编一个：页面、库里的历史都按它配对，跨轮次也不能重复
func NewToolCallID() string { return "call_" + rand.Text() }

// ToolResult 工具执行结果
type ToolResult struct {
	CallID  string `json:"callId"`            // 对应的 tool call ID
	Name    string `json:"name"`              // 函数名
	Content string `json:"content"`           // 执行结果（失败时为错误说明）
	IsError bool   `json:"isError,omitempty"` // 执行失败；认得的提供商（Claude）会把它告诉模型
	// ErrorKind 执行失败的类别（not_found / invalid_params / permission_denied / unknown_tool / tool_error 等，
	// 与 AI 应用页的工具错误同一套）；页面按它写，不交给模型
	ErrorKind string `json:"errorKind,omitempty"`
}

// ToolDefinition 工具定义（Function Calling Schema）
type ToolDefinition struct {
	Name        string          // 函数名
	Description string          // 描述
	Parameters  json.RawMessage // JSON Schema
	// Strict 参数必须合乎 Parameters 的结构（嵌套对象多的交报告工具用）：支持的厂商据此约束模型输出，
	// 不支持的忽略；服务端照常按完整结构校验。
	// 适配层的契约：properties 按 Parameters 里的键顺序发（约束解码按这个顺序生成字段，写过的字段之前的回不去）；
	// 厂商不支持而去掉的约束（长度、条数等）写进该字段的说明
	Strict bool
}

// Chunk 流式响应块
type Chunk struct {
	Type     ChunkType // 类型
	Content  string    // 文本片段（Type=ChunkText 时使用）
	ToolCall *ToolCall // Tool Call 信息（Type=ChunkToolCall 时使用）
	Error    error     // 错误信息（Type=ChunkError 时使用）
	Usage    *Usage    // Token 使用量（Type=ChunkDone 时可能返回；ChunkError 时带上出错前已知的用量）
	// FinishReason 模型为什么停（Type=ChunkDone 时；提供商没给时为空）
	FinishReason FinishReason

	// ProviderTurn 本轮完整回答的提供商原始形式（Type=ChunkDone 时可能返回），调用方存进 Message.ProviderTurn
	ProviderTurn any
}

// Usage Token 使用量。各家换算成同一口径：
//   - InputTokens 含缓存读与缓存写的部分（三者单价不同，这里合计）
//   - ReasoningOutputTokens 是 OutputTokens 里的一部分；提供商不单列推理时为 0
//
// 预算按输入（扣掉读缓存）、输出、读缓存三项记，读缓存不计入输入上限（换算在 ai 的 budgetChargeOf）
type Usage struct {
	InputTokens              int `json:"inputTokens"`
	OutputTokens             int `json:"outputTokens"`
	CacheReadInputTokens     int `json:"cacheReadInputTokens,omitempty"`
	CacheCreationInputTokens int `json:"cacheCreationInputTokens,omitempty"`
	ReasoningOutputTokens    int `json:"reasoningOutputTokens,omitempty"`
}

// FinishReason 模型为什么停（各家的停止原因换成同一组取值，与大模型约定的 finish_reasons 一致）
type FinishReason string

const (
	FinishStop          FinishReason = "stop"           // 说完了
	FinishToolCalls     FinishReason = "tool_calls"     // 要调工具
	FinishLength        FinishReason = "length"         // 到了输出上限
	FinishContentFilter FinishReason = "content_filter" // 被安全审核拦下
)

// ChunkType 响应块类型
type ChunkType string

const (
	ChunkText     ChunkType = "text"      // 文本片段
	ChunkToolCall ChunkType = "tool_call" // 工具调用
	ChunkDone     ChunkType = "done"      // 响应结束
	ChunkError    ChunkType = "error"     // 错误
)

// Config LLM 配置
type Config struct {
	Provider string // gemini / openai / anthropic / ollama / bedrock
	APIKey   string // API Key（Ollama 可为空；Anthropic 为空时走 SDK 凭证链，集群里是 WIF；Bedrock 为 API key，Bearer 鉴权）
	Model    string // 模型名称 (e.g. gemini-2.0-flash)
	BaseURL  string // 自定义 API 地址（Ollama 等自部署服务使用）
	Region   string // 云区域（Bedrock 使用；来自 Master 配置，不来自数据库）
}
