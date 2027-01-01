// atlhyper_master_v2/ai/context.go
// 上下文管理器
// 根据 Provider 的 context_window 在发送前裁剪消息，防止静默截断
package ai

import (
	"AtlHyper/atlhyper_master/investigate/llm"
)

// ContextManager 上下文管理器
type ContextManager struct {
	contextWindow int // Provider 上下文窗口 (tokens), 0 = 不裁剪
	outputReserve int // 为输出保留的 token 数
}

// NewContextManager 创建上下文管理器
func NewContextManager(contextWindow int) *ContextManager {
	if contextWindow <= 0 {
		return &ContextManager{contextWindow: 0}
	}
	// 为输出保留 ~20% 的上下文
	reserve := contextWindow / 5
	if reserve < 1000 {
		reserve = 1000
	}
	return &ContextManager{
		contextWindow: contextWindow,
		outputReserve: reserve,
	}
}

// FitRequest 裁剪这次请求的消息以适应上下文窗口，返回是否裁了。系统提示词与工具定义都占窗口，一并算进去。
// 以「一问一答」为单位（一条用户消息 + 其后的助手 / 工具消息）从最旧的整轮丢起：
// ⛔ 不把工具调用与它的结果拆开（拆开后 Claude 等提供商拒收孤立的工具结果）。
// question 是这次提问的下标：从它起是正在进行的这一轮，总是整轮保留（哪怕单独就超了，交给提供商报错，也不拆）
func (cm *ContextManager) FitRequest(req *llm.Request, question int) bool {
	if cm.contextWindow <= 0 || question <= 0 || question >= len(req.Messages) {
		return false
	}
	messages := req.Messages
	budget := cm.contextWindow - cm.outputReserve - estimateRequestTokens(&llm.Request{SystemPrompt: req.SystemPrompt, Tools: req.Tools, Messages: messages[question:]})
	keepFrom := question
	starts := turnStarts(question, func(i int) string { return messages[i].Role })
	for i, end := len(starts)-1, question; i >= 0; i-- {
		for j := starts[i]; j < end; j++ {
			budget -= estimateMessageTokens(&messages[j])
		}
		if budget < 0 {
			break
		}
		keepFrom, end = starts[i], starts[i]
	}
	req.Messages = messages[keepFrom:]
	return keepFrom > 0
}

// turnStarts 每一轮的起点下标（一轮从一条用户消息开始；开头若不是用户消息，自成一轮）。n 为 0 时返回 [0]
func turnStarts(n int, role func(int) string) []int {
	starts := []int{0}
	for i := 1; i < n; i++ {
		if role(i) == "user" {
			starts = append(starts, i)
		}
	}
	return starts
}

// recentTurnsStart 最多保留 maxMessages 条时的起点：只在一轮的开头切，⛔ 不切进一轮中间；
// 最新一轮比上限还长时整轮保留
func recentTurnsStart(n, maxMessages int, role func(int) string) int {
	starts := turnStarts(n, role)
	for _, st := range starts {
		if n-st <= maxMessages {
			return st
		}
	}
	return starts[len(starts)-1]
}

// estimateTokens 估算文本的 token 数
// 粗估: 英文 ~4 chars/token, 中文 ~1.5 chars/token
// 取保守值: 1 token ≈ 2.5 字符
func estimateTokens(text string) int {
	chars := len([]rune(text))
	return (chars*10 + 24) / 25 // 等价于 chars / 2.5 向上取整
}

// estimateMessageTokens 估算单条消息的 token 数
func estimateMessageTokens(msg *llm.Message) int {
	tokens := estimateTokens(msg.Content)
	for _, tc := range msg.ToolCalls {
		tokens += estimateTokens(tc.Params) + 20
	}
	if msg.ToolResult != nil {
		tokens += estimateTokens(msg.ToolResult.Content) + 20
	}
	return tokens + 5 // 消息 overhead
}

// toolResultMaxLen 根据 context_window 决定 Tool 结果最大字符数
func toolResultMaxLen(contextWindow int) int {
	if contextWindow <= 0 {
		return 32000
	}
	if contextWindow <= 8192 {
		return 2000
	}
	if contextWindow <= 32768 {
		return 8000
	}
	return 32000
}

// inputBudget 已知上下文窗口时一次请求的输入能用多少 token：与对话同一个留给输出的比例（20%，至少 1000）
func inputBudget(contextWindow int) int {
	return contextWindow - NewContextManager(contextWindow).outputReserve
}

// estimateRequestTokens 一次请求的输入估多少 token：系统提示词、全部消息、工具定义（名字、说明、参数结构）
func estimateRequestTokens(req *llm.Request) int {
	n := estimateTokens(req.SystemPrompt)
	for i := range req.Messages {
		n += estimateMessageTokens(&req.Messages[i])
	}
	for _, td := range req.Tools {
		n += estimateTokens(td.Name) + estimateTokens(td.Description) + estimateTokens(string(td.Parameters)) + 10
	}
	return n
}

// overInputBudget 已知窗口且这次请求估出来放不下；窗口未知（0）时不限
func overInputBudget(contextWindow int, req *llm.Request) bool {
	return contextWindow > 0 && estimateRequestTokens(req) > inputBudget(contextWindow)
}
