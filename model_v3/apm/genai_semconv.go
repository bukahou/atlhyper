package apm

// OpenTelemetry 大模型约定（open-telemetry/semantic-conventions-genai，状态 Development，名字还会变）。
// 发的一方（Master 的 AI 埋点）与读的一方（Agent 的 genai 查询）都只认这里；约定改名时只改这一处。

// 链路属性名
const (
	GenAIAttrOperationName = "gen_ai.operation.name"
	GenAIAttrProviderName  = "gen_ai.provider.name"
	GenAIAttrRequestModel  = "gen_ai.request.model"
	GenAIAttrResponseModel = "gen_ai.response.model"
	// GenAIAttrFinishReasons 字符串数组（ClickHouse 里存成 JSON 数组文本）
	GenAIAttrFinishReasons = "gen_ai.response.finish_reasons"

	// 用量：输入含缓存读与缓存写的部分；推理是输出里的一部分
	GenAIAttrInputTokens              = "gen_ai.usage.input_tokens"
	GenAIAttrOutputTokens             = "gen_ai.usage.output_tokens"
	GenAIAttrCacheReadInputTokens     = "gen_ai.usage.cache_read.input_tokens"
	GenAIAttrCacheCreationInputTokens = "gen_ai.usage.cache_creation.input_tokens"
	GenAIAttrReasoningOutputTokens    = "gen_ai.usage.reasoning.output_tokens"

	GenAIAttrAgentName      = "gen_ai.agent.name"
	GenAIAttrConversationID = "gen_ai.conversation.id"
	GenAIAttrToolName       = "gen_ai.tool.name"
	GenAIAttrToolCallID     = "gen_ai.tool.call.id"
	GenAIAttrToolType       = "gen_ai.tool.type"

	// 内容：服务明确打开采集后才有（默认不采集）
	GenAIAttrInputMessages      = "gen_ai.input.messages"
	GenAIAttrOutputMessages     = "gen_ai.output.messages"
	GenAIAttrSystemInstructions = "gen_ai.system_instructions"

	// AttrErrorType 通用约定的失败类别（低基数的枚举值，不是错误文字）
	AttrErrorType = "error.type"
	// ErrorTypeOther 约定里「出错了、但没有更具体的类别」的取值
	ErrorTypeOther = "_OTHER"
)

// gen_ai.operation.name 的取值
const (
	GenAIOpChat            = "chat"
	GenAIOpTextCompletion  = "text_completion"
	GenAIOpGenerateContent = "generate_content"
	GenAIOpInvokeAgent     = "invoke_agent"
	GenAIOpExecuteTool     = "execute_tool"
)

// GenAIInferenceOps 问模型的操作。用量只加在这些段上：外层 invoke_agent 也可能带用量，加进来会重复计数
var GenAIInferenceOps = []string{GenAIOpChat, GenAIOpTextCompletion, GenAIOpGenerateContent}

// gen_ai.response.finish_reasons 里的取值（AtlHyper 自己发的；别的服务可能带提供商原样的值）
const (
	GenAIFinishStop          = "stop"
	GenAIFinishToolCalls     = "tool_calls"
	GenAIFinishLength        = "length"
	GenAIFinishContentFilter = "content_filter"
)

// AtlHyper 自己加的（约定里没有的）：名字放在 atlhyper 名下，不占 gen_ai 的命名
const (
	// AtlHyperAttrIncidentID 事件分析 / 复盘起草这次调用是为哪个事件（invoke_agent 段上）
	AtlHyperAttrIncidentID = "atlhyper.incident.id"
	// AtlHyperAttrCommandAction 经指令通道让 Agent 做的动作；AtlHyperAttrQueryShared 没有另发、等的是同时到达的同一条查询
	AtlHyperAttrCommandAction = "atlhyper.command.action"
	AtlHyperAttrQueryShared   = "atlhyper.query.shared"
	// AtlHyperAttrToolResultChars 一次工具调用交给模型的结果有多少个字符（execute_tool 段上；失败的不记）
	AtlHyperAttrToolResultChars = "atlhyper.tool.result_chars"
	// AtlHyperEventFirstChunk 问模型的那一段收到第一块回答的时刻（段事件，事件时间减段开始 = 首个 token 时间）
	AtlHyperEventFirstChunk = "atlhyper.first_chunk"
)

// AtlHyper 自己的用途（gen_ai.agent.name）
const (
	GenAIAgentInvestigate      = "atlhyper.investigate"       // 有人提问（调查页）
	GenAIAgentIncidentAnalysis = "atlhyper.incident_analysis" // 事件的深度分析
	GenAIAgentPostmortem       = "atlhyper.postmortem"        // 复盘起草
	GenAIAgentBackground       = "atlhyper.background"        // 后台单轮摘要
)
