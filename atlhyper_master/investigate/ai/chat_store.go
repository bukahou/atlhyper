package ai

import (
	"context"
	"encoding/json"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// persistFinalAssistantMessage 持久化最终的 assistant 消息（纯文本回答，带引用时一起存）；end 是回答为什么停，
// incomplete = 这次提问前面有没存上的（提问、各轮、工具结果）
// tool_use 相关的 assistant 消息已在 persistAssistantWithToolCalls 中保存
func (s *aiServiceImpl) persistFinalAssistantMessage(ctx context.Context, convID int64, content string, refs *model.ChatRefs, end AnalyzeEnd, incomplete bool) error {
	// 只有当有内容时才保存（避免空消息）
	var saveErr error
	if content != "" {
		msg := &database.AIMessage{
			ConversationID:    convID,
			Role:              "assistant",
			Content:           content,
			EndReason:         string(end),
			HistoryIncomplete: incomplete,
			CreatedAt:         time.Now(),
		}
		if refs != nil {
			if b, err := json.Marshal(refs); err == nil {
				msg.Refs = string(b)
			} else {
				log.Warn("引用序列化失败", "conv", convID, "err", err)
			}
		}

		if err := s.msgRepo.Create(ctx, msg); err != nil {
			log.Warn("持久化 assistant 消息失败", "err", err)
			saveErr = err
		}
	}

	s.accumulateConversationStats(ctx, convID, 0, 0, 0) // 用量由收尾时的记账另加
	return saveErr
}

// accumulateConversationStats 把这一次的用量加进对话的累计值，并更新消息数与最后提问时刻（用量为 0 时只更新后两项）
func (s *aiServiceImpl) accumulateConversationStats(ctx context.Context, convID int64, inputTokens, outputTokens, toolCalls int) {
	usage := database.AIConversationUsage{InputTokens: int64(inputTokens), OutputTokens: int64(outputTokens), ToolCalls: toolCalls}
	if err := s.convRepo.RecordActivity(ctx, convID, usage, time.Now()); err != nil {
		log.Warn("更新对话统计失败", "conv", convID, "err", err)
	}
}

// persistToolResultMessage 持久化 tool 结果消息（stored 为 nil = 失败或没执行的说明）
// Anthropic 要求 tool_use 后必须有 tool_result，所以必须保存以便历史加载
func (s *aiServiceImpl) persistToolResultMessage(ctx context.Context, convID int64, toolResult *llm.ToolResult, stored *toolbase.Stored) error {
	msg, err := toolMessageRow(convID, *toolResult, stored, time.Now())
	if err != nil {
		log.Warn("序列化 tool 结果失败", "err", err)
		return err
	}
	if err := s.msgRepo.Create(ctx, msg); err != nil {
		log.Warn("持久化 tool 结果消息失败", "err", err)
		return err
	}
	return nil
}

// persistAssistantWithToolCalls 持久化带 tool_use 的 assistant 消息
// 必须在 tool_result 之前保存，以满足 Anthropic API 的消息顺序要求
func (s *aiServiceImpl) persistAssistantWithToolCalls(ctx context.Context, convID int64, content string, toolCalls []llm.ToolCall) error {
	msg := &database.AIMessage{
		ConversationID: convID,
		Role:           "assistant",
		Content:        content,
		CreatedAt:      time.Now(),
	}

	if len(toolCalls) > 0 {
		tcJSON, _ := json.Marshal(toolCalls)
		msg.ToolCalls = string(tcJSON)
	}

	if err := s.msgRepo.Create(ctx, msg); err != nil {
		log.Warn("持久化 assistant(tool_use) 消息失败", "err", err)
		return err
	}
	return nil
}

// storedToolResult 库里 tool 消息的形态：工具结果 + 回答里的图（没有图时不写这个键）
type storedToolResult struct {
	*llm.ToolResult
	Figure json.RawMessage `json:"figure,omitempty"`
	// ViewAt 没交给 AI 的一步：人到资源页上哪个对象去看（随占位存下）
	ViewAt *model.AIToolViewAt `json:"viewAt,omitempty"`
}

// storedRefs 库里最终回答带的引用；没有或解析不了为 nil
func storedRefs(m *database.AIMessage) *model.ChatRefs {
	if m.Role != "assistant" || m.Refs == "" {
		return nil
	}
	var refs model.ChatRefs
	if err := json.Unmarshal([]byte(m.Refs), &refs); err != nil {
		log.Warn("库里的引用解析失败", "message", m.ID, "err", err)
		return nil
	}
	return &refs
}

// storedFigure 库里一条 tool 消息带的图；没有为 nil
func storedFigure(m *database.AIMessage) json.RawMessage {
	if m.Role != "tool" || m.Content == "" {
		return nil
	}
	var s struct {
		Figure json.RawMessage `json:"figure"`
	}
	if json.Unmarshal([]byte(m.Content), &s) != nil || len(s.Figure) == 0 {
		return nil
	}
	return s.Figure
}

// storedViewAt 库里一条没交给 AI 的工具结果存下的「到资源页查看」；没有为 nil
func storedViewAt(m *database.AIMessage) *model.AIToolViewAt {
	if m.Role != "tool" || m.Content == "" {
		return nil
	}
	var s struct {
		ViewAt *model.AIToolViewAt `json:"viewAt"`
	}
	if json.Unmarshal([]byte(m.Content), &s) != nil {
		return nil
	}
	return s.ViewAt
}

// decodeStoredMessage 库里的一条消息 → 结构化形态：assistant 的工具调用、tool 消息的结果在库里以 JSON 存放。
// 读旧数据时字段名大小写不敏感（旧行的键是 Go 字段名）
func decodeStoredMessage(m *database.AIMessage) llm.Message {
	msg := llm.Message{Role: m.Role, Content: m.Content}
	if m.Role == "assistant" && m.ToolCalls != "" {
		var tcs []llm.ToolCall
		if err := json.Unmarshal([]byte(m.ToolCalls), &tcs); err == nil {
			msg.ToolCalls = tcs
		} else {
			log.Warn("库里的工具调用解析失败", "message", m.ID, "err", err)
		}
	}
	if m.Role == "tool" && m.Content != "" {
		var tr llm.ToolResult
		if err := json.Unmarshal([]byte(m.Content), &tr); err == nil {
			msg.ToolResult = &tr
			msg.Content = "" // 结果在 ToolResult 里
		} else {
			log.Warn("库里的工具结果解析失败", "message", m.ID, "err", err)
		}
	}
	return msg
}
