package ai

import (
	"context"
	"fmt"

	"AtlHyper/atlhyper_master_v2/ai/llm"
)

// modelMeter 问模型并累计用量。对话与调查都经它问，用量只在这一处累计：成功、失败、被打断的都计
type modelMeter struct {
	client llm.LLMClient
	asked  int // 问过几次
	usage  llm.Usage
}

// ask 问一次模型并读完这一轮（onText 可为 nil）；出错时已收到的部分照样返回。上下文已经结束时不问
func (m *modelMeter) ask(ctx context.Context, req *llm.Request, onText func(string)) (llm.StreamResult, error) {
	if err := ctx.Err(); err != nil {
		return llm.StreamResult{}, fmt.Errorf("LLM 调用失败: %w", err)
	}
	m.asked++
	stream, err := m.client.ChatStream(ctx, req)
	if err != nil {
		return llm.StreamResult{}, fmt.Errorf("LLM 调用失败: %w", err)
	}
	res, err := llm.ReadStream(ctx, stream, onText)
	if u := res.Usage; u != nil {
		m.usage.InputTokens += u.InputTokens
		m.usage.OutputTokens += u.OutputTokens
		m.usage.CacheReadInputTokens += u.CacheReadInputTokens
		m.usage.CacheCreationInputTokens += u.CacheCreationInputTokens
		m.usage.ReasoningOutputTokens += u.ReasoningOutputTokens
	}
	if err != nil {
		return res, fmt.Errorf("LLM 流错误: %w", err)
	}
	return res, nil
}
