// atlhyper_master_v2/ai/analyze_loop.go
// 分析用的多轮 Tool Calling 循环（与 Provider / 预算 / 存储解耦，便于测试）
package ai

import (
	"context"
	"fmt"

	"AtlHyper/atlhyper_master_v2/ai/llm"
)

// evidenceReminderMarker 取证提示的固定前缀（测试据此识别）
const evidenceReminderMarker = "[系统提示] 你还没有调用任何工具取证"

// evidenceReminder 第 1 轮零 tool call 时追加的提示。只提醒、不禁止：模型给出理由后仍可收尾。
// 有交报告的工具时叫它用这个工具交（只输出文字算没交报告），与系统提示词、剩余轮次提示一致
func evidenceReminder(finish *llm.ToolDefinition) string {
	head := evidenceReminderMarker + "。请先调用工具收集证据（事件、Pod / 节点状态、日志、指标等），再基于证据给出结论。"
	if finish != nil {
		return head + fmt.Sprintf("若确实无需取证，请说明原因后调用 %s 交报告。", finish.Name)
	}
	return head + "若确实无需取证，请说明原因后直接输出最终报告。"
}

// toolExecFunc 执行一次工具调用
type toolExecFunc func(ctx context.Context, tc *llm.ToolCall) (string, error)

// loopParams 循环参数
type loopParams struct {
	SystemPrompt  string
	UserPrompt    string
	MaxRounds     int
	Tools         []llm.ToolDefinition
	MaxToolResult int
	// Finish 交报告的工具（在 Tools 里）：调用成功即收尾；最后一轮只执行它。为 nil 时按「某轮不调工具」收尾
	Finish *llm.ToolDefinition
	// OnStep 每轮工具执行完通知一次；nil = 不通知
	OnStep func(AnalyzeStep)
}

// loopOutcome 循环结果
type loopOutcome struct {
	Response     string // 最终报告文本；轮次用尽时为空
	Finished     bool   // 交报告的工具调用成功了
	Rounds       int
	ToolCalls    int
	InputTokens  int
	OutputTokens int
	Steps        []AnalyzeStep
}

// runToolLoop 多轮 Tool Calling：
//   - 某轮零 tool call → 视为最终报告收尾
//   - 例外：第 1 轮零 tool call 且仍有余轮 → 追加取证提示重试一次（至多一次）
//   - 有交报告的工具时：它调用成功即收尾（同一轮里排在它之后的调用不执行）；参数不合法时把错误交回去，模型改了再交
//   - 每一轮给的工具清单都一样：中途换清单会让之前各轮的思考块失效（Anthropic 直接 400），也让提示词缓存失效
//   - 最后一轮起只执行交报告的工具，别的调用回「已是最后一轮」不执行；还没交就再给一轮（至多一轮），仍不交按轮次用尽收尾
//   - LLM 流出错 → 返回错误（⛔ 不把半截文本当报告）
func runToolLoop(ctx context.Context, client llm.LLMClient, exec toolExecFunc, p loopParams) (*loopOutcome, error) {
	out := &loopOutcome{}
	record := func(step AnalyzeStep) {
		out.Steps = append(out.Steps, step)
		if p.OnStep != nil {
			p.OnStep(step)
		}
	}
	messages := []llm.Message{{Role: "user", Content: p.UserPrompt}}
	reminded := false

	// 系统提示词与工具清单逐字不变；剩余轮次附在每轮最后一条工具结果上（只在本次请求的记录里）
	for round := 1; round <= p.MaxRounds+1; round++ {
		final := round >= p.MaxRounds // 最后一轮，或它之后补的那一轮
		out.Rounds = round
		req := &llm.Request{SystemPrompt: p.SystemPrompt, Messages: messages, Tools: p.Tools}

		stream, err := client.ChatStream(ctx, req)
		if err != nil {
			return out, fmt.Errorf("第 %d 轮 LLM 调用失败: %w", round, err)
		}
		res, err := llm.ReadStream(ctx, stream, nil)
		text, toolCalls, providerTurn := res.Text, res.ToolCalls, res.ProviderTurn
		if res.Usage != nil {
			out.InputTokens += res.Usage.InputTokens
			out.OutputTokens += res.Usage.OutputTokens
		}
		if err != nil {
			return out, fmt.Errorf("第 %d 轮 LLM 流错误: %w", round, err)
		}

		if len(toolCalls) == 0 {
			// ③ 第 1 轮就直接下结论 → 提醒先取证，重试一次
			if round == 1 && !reminded && round < p.MaxRounds && len(p.Tools) > 0 {
				reminded = true
				if text != "" {
					messages = append(messages, llm.Message{Role: "assistant", Content: text, ProviderTurn: providerTurn})
				}
				messages = append(messages, llm.Message{Role: "user", Content: evidenceReminder(p.Finish)})
				continue
			}
			out.Response = text
			return out, nil
		}

		if len(toolCalls) > MaxToolCallsPerRound {
			toolCalls = toolCalls[:MaxToolCallsPerRound]
		}
		out.ToolCalls += len(toolCalls)
		step := AnalyzeStep{Round: round, Thinking: text}
		messages = append(messages, llm.Message{Role: "assistant", Content: text, ToolCalls: toolCalls, ProviderTurn: providerTurn})

		for i := range toolCalls {
			tc := toolCalls[i]
			var result string
			var err error
			if final && (p.Finish == nil || tc.Name != p.Finish.Name) {
				err = errFinalRound // 最后一轮只执行交报告的工具
			} else {
				result, err = exec(ctx, &tc)
			}
			isError := err != nil
			if isError {
				result = fmt.Sprintf("执行失败: %v", err)
			}
			step.ToolCalls = append(step.ToolCalls, ToolCallRecord{
				Tool: tc.Name, Params: tc.Params, ResultSummary: clipToolResult(result, 500),
			})
			if p.Finish != nil && tc.Name == p.Finish.Name && !isError {
				out.Finished = true
				out.Response = text
				record(step)
				return out, nil
			}
			content := clipToolResult(result, p.MaxToolResult)
			if i == len(toolCalls)-1 {
				content += analyzeBudgetHint(max(p.MaxRounds-round, 0), p.Finish)
			}
			messages = append(messages, llm.Message{
				Role:       "tool",
				ToolResult: &llm.ToolResult{CallID: tc.ID, Name: tc.Name, Content: content, IsError: isError},
			})
		}
		record(step)
		if round > p.MaxRounds {
			break // 补的那一轮也没收尾
		}
	}
	return out, nil // 轮次用尽：Response 为空，由调用方判定
}

// errFinalRound 最后一轮里调了交报告以外的工具：不执行，告诉模型
var errFinalRound = fmt.Errorf("已是最后一轮，这个工具不再执行")

// analyzeBudgetHint 附在一轮最后一条工具结果上的剩余调查轮次；有交报告的工具时只说用它交（与系统提示词一致）
func analyzeBudgetHint(remaining int, finish *llm.ToolDefinition) string {
	if finish != nil {
		if remaining <= 1 {
			return fmt.Sprintf("\n\n[系统提示] 下一轮是最后一轮，只执行 %s，别的工具不再执行。请基于已有信息用它交报告。", finish.Name)
		}
		return fmt.Sprintf("\n\n[系统提示] 剩余调查轮次: %d。如果信息已足够，请调用 %s 交报告。", remaining, finish.Name)
	}
	if remaining <= 1 {
		return "\n\n[系统提示] 下一轮是最后一轮，工具不再执行。请基于已有信息输出最终分析报告。"
	}
	return fmt.Sprintf("\n\n[系统提示] 剩余调查轮次: %d。如果信息已足够，请直接返回最终分析报告，不要调用工具。", remaining)
}
