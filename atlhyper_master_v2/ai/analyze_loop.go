// atlhyper_master_v2/ai/analyze_loop.go
// 分析用的多轮 Tool Calling 循环（与 Provider / 预算 / 存储解耦，便于测试）
package ai

import (
	"context"
	"errors"
	"fmt"

	"AtlHyper/atlhyper_master_v2/ai/llm"
	"AtlHyper/atlhyper_master_v2/ai/toolbase"
	"AtlHyper/atlhyper_master_v2/ai/toolbase/scrub"
	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/model_v3/command"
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

// toolOutput 一次工具调用交回循环的：给模型的话，以及记进调查步骤时要的权限、档与留存策略
type toolOutput struct {
	Text string
	// Record 步骤只存这一句（读代码的仓库、提交、路径、行段）；空 = 照 Text 截
	Record string
	Access toolkit.Access
	Label  string
	Keep   toolbase.Retention
	// Withheld 没交给 AI（没有执行）：步骤里只记原因、哪一类、到资源页哪个对象去看
	Withheld *toolbase.Withheld
	// Redactions 交给 AI 之前兜底换掉的计数；Narrowed 按名单去掉了什么
	Redactions []scrub.Count
	Narrowed   command.Narrowing
}

// finishOutput 交报告的工具的结果：形状档、不要权限、照存
func finishOutput(text string) toolOutput {
	return toolOutput{Text: text, Access: toolkit.Access{Sensitivity: toolkit.S0Shape}, Keep: toolbase.Retention{Store: true}}
}

// toolExecFunc 执行一次工具调用
type toolExecFunc func(ctx context.Context, tc *llm.ToolCall) (toolOutput, error)

// loopParams 循环参数
type loopParams struct {
	SystemPrompt  string
	UserPrompt    string
	MaxRounds     int
	Tools         []llm.ToolDefinition
	MaxToolResult int
	// Finish 交报告的工具（在 Tools 里）：调用成功即收尾；收尾的几轮只能调它。为 nil 时按「某轮不调工具」收尾
	Finish *llm.ToolDefinition
	// Parts 交报告之前先交的部分（工具名，在 Tools 里）：不算取证，收下了不挡同一轮后面的交报告，被退回时挡下；收尾的几轮不执行
	Parts map[string]bool
	// OnStep 每轮工具执行完通知一次；nil = 不通知
	OnStep func(AnalyzeStep)
	// ContextWindow 模型的上下文窗口（token）：每轮发之前估整次请求，放不下就不发、按「预算用尽」结束；0 = 未知，不限
	ContextWindow int
}

// loopOutcome 循环结果
type loopOutcome struct {
	End      AnalyzeEnd // 为什么停（每一种结束都有）
	Response string     // 最终报告文本；轮次用尽时为空
	Finished bool       // 交报告的工具调用成功了
	Rounds   int
	// ToolCalls 真正执行了几次（交给执行器的：成功、失败、不交给 AI 的都算）；RequestedCalls 模型一共提了几次
	// （含超过每轮上限的、收尾轮里不执行的、交报告成功之后没执行的、没收下的那次交报告）
	ToolCalls      int
	RequestedCalls int
	InputTokens    int
	OutputTokens   int
	// CacheReadTokens 输入里读缓存的部分（预算单独记）
	CacheReadTokens int
	Steps           []AnalyzeStep
	// ReportRejections 交报告的工具因参数不合格被退回了几次；LastReportIssues 最后一次退回的各处
	ReportRejections int
	LastReportIssues []toolkit.ParamIssue
}

// closingRounds 有交报告的工具时留几轮只交报告：轮数够时留两轮（第一次交的被退回还能改一次），否则留一轮
func closingRounds(maxRounds int) int {
	if maxRounds >= 4 {
		return 2
	}
	return 1
}

// closingFrom 从第几轮起进入收尾：有交报告的工具时只能调它；没有时最后一轮不许调工具
func closingFrom(p loopParams) int {
	if p.Finish == nil {
		return p.MaxRounds
	}
	return p.MaxRounds - closingRounds(p.MaxRounds) + 1
}

// runToolLoop 多轮 Tool Calling，轮数不超过 MaxRounds：
//   - 某轮零 tool call → 视为最终报告收尾
//   - 例外：第 1 轮零 tool call 且仍有余轮 → 追加取证提示重试一次（至多一次）
//   - 有交报告的工具时：它调用成功即收尾（同一轮里排在它之后的调用不执行）；参数不合法时把错误交回去，模型改了再交。
//     同一轮里排在它前面的取证执行过了时不收：报告只能用模型交报告时已经看到的结果，下一轮看过再交（收尾的几轮取证不执行，不会遇到）
//   - 每一轮给的工具清单都一样：中途换清单会让之前各轮的思考块失效（Anthropic 直接 400），也让提示词缓存失效；
//     收尾的几轮用 ToolChoice 要求只调交报告的工具（没有交报告的工具时最后一轮不许调工具），别的调用回「不再执行」
//   - 剩余轮次的提示作为一条用户消息跟在工具结果后面（⛔ 不夹在工具结果里：模型会把工具结果里的指令当成数据）
//   - LLM 流出错 → 返回错误（⛔ 不把半截文本当报告）；流正常读完但停止原因是到了输出上限或被安全审核拦下 →
//     这一轮的工具一个都不执行、报告不收，按截断 / 被拦下结束（用量照记）
//   - 已知上下文窗口时每轮发之前估整次请求（系统提示词、消息、工具定义），放不下就不发，按「预算用尽」结束
//   - 每一种结束都记在 End（AnalyzeEnds 之一）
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
	closing := closingFrom(p)

	for round := 1; round <= p.MaxRounds; round++ {
		out.Rounds = round
		final := round >= closing
		req := &llm.Request{SystemPrompt: p.SystemPrompt, Messages: messages, Tools: p.Tools}
		if final && len(p.Tools) > 0 {
			if p.Finish != nil {
				req.ToolChoice = llm.RequireTool(p.Finish.Name)
			} else {
				req.ToolChoice = llm.ToolChoice{Mode: llm.ToolChoiceNone}
			}
		}

		if overInputBudget(p.ContextWindow, req) {
			out.Rounds = round - 1
			out.End = EndInputBudget
			return out, nil
		}
		stream, err := client.ChatStream(ctx, req)
		if err != nil {
			out.End = EndModelError
			return out, fmt.Errorf("第 %d 轮 LLM 调用失败: %w", round, err)
		}
		res, err := llm.ReadStream(ctx, stream, nil)
		text, toolCalls, providerTurn := res.Text, res.ToolCalls, res.ProviderTurn
		if res.Usage != nil {
			out.InputTokens += res.Usage.InputTokens
			out.OutputTokens += res.Usage.OutputTokens
			out.CacheReadTokens += res.Usage.CacheReadInputTokens
		}
		if err != nil {
			out.End = EndModelError
			return out, fmt.Errorf("第 %d 轮 LLM 流错误: %w", round, err)
		}
		if end := endOfStop(res.FinishReason); end != "" {
			out.RequestedCalls += len(toolCalls)
			out.End = end
			return out, nil
		}

		if len(toolCalls) == 0 {
			// 第 1 轮就直接下结论 → 提醒先取证，重试一次
			if round == 1 && !reminded && round < p.MaxRounds && len(p.Tools) > 0 && !final {
				reminded = true
				if text != "" {
					messages = append(messages, llm.Message{Role: "assistant", Content: text, ProviderTurn: providerTurn})
				}
				messages = append(messages, llm.Message{Role: "user", Content: evidenceReminder(p.Finish)})
				continue
			}
			out.Response = text
			out.End = p.endWithoutReport(out)
			return out, nil
		}

		out.RequestedCalls += len(toolCalls)
		if len(toolCalls) > MaxToolCallsPerRound {
			toolCalls = toolCalls[:MaxToolCallsPerRound]
		}
		step := AnalyzeStep{Round: round, Thinking: text}
		messages = append(messages, llm.Message{Role: "assistant", Content: text, ToolCalls: toolCalls, ProviderTurn: providerTurn})

		fresh := false        // 这一轮已经执行过取证：结果模型还没看到
		partRejected := false // 这一轮先交的部分被退回了：退回的原因模型还没看到
		for i := range toolCalls {
			tc := toolCalls[i]
			isFinish := p.Finish != nil && tc.Name == p.Finish.Name
			isPart := p.Parts[tc.Name]
			var ran toolOutput
			var err error
			switch {
			case final && !isFinish:
				err = errFinalRound // 收尾的几轮只执行交报告的工具
			case isFinish && fresh:
				// 同一轮排在前面的取证结果模型交报告时还没看到：这次不收，结果交给它看过、下一轮再交
				err = errFinishBeforeSeen
			case isFinish && partRejected:
				err = errFinishAfterPartRejected
			default:
				ran, err = exec(ctx, &tc)
				out.ToolCalls++
				switch {
				case isPart:
					partRejected = partRejected || err != nil
				case !isFinish:
					fresh = true
				}
			}
			result := ran.Text
			isError := err != nil
			var issues []toolkit.ParamIssue
			var held *toolbase.WithheldError
			switch {
			case errors.As(err, &held):
				// 不交给 AI（没有执行）：模型拿到哪一类没交出、改看什么；步骤里记占位（带要的权限与档）
				result = held.Error()
				w := held.Withheld
				ran = toolOutput{Access: held.Access, Label: held.Label, Withheld: &w}
			case isError:
				// 失败的说明是我们自己写的话：形状档、照存
				result = fmt.Sprintf("执行失败: %v", err)
				issues = toolkit.Issues(err)
				ran = toolOutput{Access: toolkit.Access{Sensitivity: toolkit.S0Shape}, Keep: toolbase.Retention{Store: true}}
			}
			if isFinish && issues != nil {
				out.ReportRejections++
				out.LastReportIssues = issues
			}
			if !errors.Is(err, errFinishBeforeSeen) && !errors.Is(err, errFinishAfterPartRejected) {
				// 没收下的那次交报告不进步骤：报告没收到，里面的改动也不算交过；模型照样拿到回执
				step.ToolCalls = append(step.ToolCalls, stepRecord(tc, result, issues, ran))
			}
			if isFinish && !isError {
				out.End = EndSubmitted
				out.Finished = true
				out.Response = text
				record(step)
				return out, nil
			}
			messages = append(messages, llm.Message{
				Role:       "tool",
				ToolResult: &llm.ToolResult{CallID: tc.ID, Name: tc.Name, Content: clipToolResult(result, p.MaxToolResult), IsError: isError},
			})
		}
		record(step)
		if round < p.MaxRounds {
			messages = append(messages, llm.Message{Role: "user", Content: analyzeBudgetHint(p.MaxRounds-round, round+1 >= closing, p.MaxRounds-closing+1, p.Finish)})
		}
	}
	out.End = p.endWithoutReport(out) // 轮次用尽：Response 为空
	return out, nil
}

// endWithoutReport 没调交报告的工具就停了：没有交报告的工具时那段文字就是结果；有时按退回过没有分没交与都被退回
func (p loopParams) endWithoutReport(out *loopOutcome) AnalyzeEnd {
	switch {
	case p.Finish == nil:
		return EndAnswered
	case out.ReportRejections > 0:
		return EndReportRejected
	default:
		return EndNoReport
	}
}

// errFinalRound 收尾的几轮里调了交报告以外的工具：不执行，告诉模型
var errFinalRound = fmt.Errorf("已到收尾，只执行交报告的工具，这个工具不再执行")

// errFinishBeforeSeen 同一轮里先取证、再交报告：取证的结果模型还没看到，这份报告不收（不算退回），看过结果再交
var errFinishBeforeSeen = fmt.Errorf("这一轮前面的查询结果你交报告时还没看到，这份报告没有收下：看完下面的结果再交（结论不变也要重交）")

// errFinishAfterPartRejected 同一轮里先交的部分被退回、又交报告：退回的原因模型还没看到，这份报告不收（不算退回），
// 看过原因、改了那一部分再交（不再交那一部分也可以直接重交报告）
var errFinishAfterPartRejected = fmt.Errorf("这一轮前面先交的部分被退回了，这份报告没有收下：看完下面退回的原因，改了那一部分重交，再交报告（不交那一部分也可以直接重交报告，结论不变也要重交）")

// analyzeBudgetHint 一轮工具结果之后的剩余轮次提示；有交报告的工具时只说用它交（与系统提示词一致）。
// closingNext = 下一轮起进入收尾；closingCount = 收尾共几轮
func analyzeBudgetHint(remaining int, closingNext bool, closingCount int, finish *llm.ToolDefinition) string {
	if finish != nil {
		if closingNext {
			return fmt.Sprintf("[系统提示] 还剩 %d 轮，接下来只能调用 %s 交报告，别的工具不再执行。请基于已有信息交报告；被退回时按退回的原因改了再交。", remaining, finish.Name)
		}
		return fmt.Sprintf("[系统提示] 剩余调查轮次: %d（最后 %d 轮只能交报告）。如果信息已足够，请调用 %s 交报告。", remaining, closingCount, finish.Name)
	}
	if closingNext {
		return "[系统提示] 下一轮是最后一轮，工具不再执行。请基于已有信息输出最终分析报告。"
	}
	return fmt.Sprintf("[系统提示] 剩余调查轮次: %d。如果信息已足够，请直接返回最终分析报告，不要调用工具。", remaining)
}

// stepRecord 一次调用记进调查步骤：留存策略说不存的（凭据档、容器日志）不存摘要、只留占位，其余照存；带上权限与档，读回时按它裁
func stepRecord(tc llm.ToolCall, result string, issues []toolkit.ParamIssue, out toolOutput) ToolCallRecord {
	access := out.Access
	rec := ToolCallRecord{Tool: tc.Name, Params: tc.Params, Issues: issues, Access: &access, Label: out.Label, Redactions: out.Redactions, Narrowed: out.Narrowed.OrNil()}
	if out.Withheld != nil {
		rec.Withheld = out.Withheld
		return rec
	}
	if !out.Keep.Store {
		rec.Withheld = &toolbase.Withheld{Reason: toolbase.WithheldSensitivity, Label: out.Label}
		return rec
	}
	summary := result
	if out.Record != "" {
		summary = out.Record
	}
	rec.ResultSummary = clipToolResult(summary, 500)
	return rec
}
