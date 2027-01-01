package ai

import (
	"context"
	"errors"
	"fmt"

	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/shared/untrusted"
)

// toolLoop 一次「问模型 → 调工具 → 再问」的循环，对话与调查（深度分析、复盘起草）共用。共同的规则只在这里：
//   - 系统提示词与工具清单每一轮都一样：中途换清单会让之前各轮的思考块失效（Anthropic 直接 400），也让提示词缓存失效；
//     收尾的几轮（closing 起）改用 closingChoice 收窄能调什么，不能强制的厂商由 loopFlow.admit 挡
//   - 流正常读完但停止原因是到了输出上限或被安全审核拦下：这一轮的工具一个都不执行（参数可能是半截的）
//   - 一轮最多执行 MaxToolCallsPerRound 个调用，后面的去掉（收尾的几轮不去：那时本来就只执行交报告的，或一个都不执行）
//   - 查来的结果放进界线交给模型（shared/untrusted）；剩余轮次的提示、交报告的回执是我们写的，在界线外面
//   - 每个调用后面都有它的结果：执行了的、不执行的、停下时还没轮到的都有，之后再问才不会被接口拒
//   - 上下文结束（用户停止、取消、超时）之后不再执行工具、不再问模型，以错误返回
//   - LLM 流出错以错误返回（⛔ 不把半截文字当结果）
//
// 两种用法不同的部分（怎么收尾、剩余轮次怎么说、结果交到哪）在 loopFlow：chatFlow 与 reportFlow
type toolLoop struct {
	model         *modelMeter
	exec          toolExecFunc
	flow          loopFlow
	systemPrompt  string
	tools         []llm.ToolDefinition
	thinking      llm.ThinkingLevel // 各轮要多强的思考；零值 = 模型默认
	maxToolResult int               // 一条工具结果交给模型的字符上限
	maxRounds     int               // 最多问几次模型
	closing       int               // 从第几次起是收尾
	closingChoice llm.ToolChoice
}

// loopFlow 一种用法自己的部分。各方法按循环里发生的先后调用，都在同一个 goroutine 里
type loopFlow interface {
	// fit 发之前按模型的上下文窗口处理这次请求（可以裁 req.Messages）；返回 false = 放不下，不发，按预算用尽结束
	fit(round int, req *llm.Request) bool
	// onText 模型写出一段文字
	onText(round int, text string)
	// noCalls 这一轮没调工具：followUp 不为空就追加这句再问一次，否则按 end 收尾
	noCalls(round int, text string) (followUp string, end AnalyzeEnd)
	// toolTurn 模型要调工具（calls 是要处理的，capped = 超过每轮上限、后面的去掉了）；返回非空 = 不处理这些调用，按它收尾
	toolTurn(ctx context.Context, round int, text string, calls []llm.ToolCall, capped bool) AnalyzeEnd
	// calling 轮到一个调用（执行之前）
	calling(ctx context.Context, round int, call llm.ToolCall)
	// admit 这个调用执行不执行；返回错误 = 不执行，错误的话交回给模型
	admit(round int, call llm.ToolCall) error
	// failureText 没执行或执行失败时交给模型的话
	failureText(err error) string
	// returned 一个调用有了结果；返回非空 = 到此收尾，这一轮后面的调用不执行
	returned(ctx context.Context, round int, r toolReturn) AnalyzeEnd
	// roundDone 这一轮的调用处理完了（包括在这一轮收尾时）
	roundDone()
	// hint 这一轮的结果之后告诉模型还剩几轮：inResult 接在最后一条结果后面，asUser 单独一条用户消息（空 = 不说）
	hint(round int) (inResult, asUser string)
	// exhausted 问完最后一轮还没收尾
	exhausted() AnalyzeEnd
}

// toolReturn 一个调用的结局：交给模型的话，与存库、步骤要的
type toolReturn struct {
	Call llm.ToolCall
	// Ran 交给执行器了（成功、失败、不交给 AI 的都算）；false = 没有执行
	Ran bool
	// Err 没有执行或执行失败的原因；nil = 成功
	Err error
	// Text 交给模型的话（没截过）
	Text string
	// Output 结果的权限、档与留存；失败与没执行的是我们自己写的话（形状档、照存），不交给 AI 的只有占位
	Output toolOutput
	// Queried 真的去查了（经工具底座执行，成功与失败都算）：Text 里有外来的文字。
	// 交报告的回执、没执行的与不交给 AI 的说明是我们自己写的
	Queried bool
}

// result 结果按 limit 截好的那一条（存库用；交给模型的见 forModel）
func (r toolReturn) result(limit int) *llm.ToolResult {
	return &llm.ToolResult{CallID: r.Call.ID, Name: r.Call.Name, Content: clipToolResult(r.Text, limit), IsError: r.Err != nil, ErrorKind: r.errorKind()}
}

// forModel 交给模型的那一条：查来的放进界线（先截再包，收尾不会被截掉）
func (r toolReturn) forModel(limit int) *llm.ToolResult {
	out := r.result(limit)
	if r.Queried {
		out.Content = wrapToolResult(out.Content)
	}
	return out
}

// wrapToolResult 查来的结果放进界线；对话里的历史结果回放时也走这里，同一份内容两次逐字相同
func wrapToolResult(content string) string { return untrusted.Wrap("工具结果", content) }

// errorKind 失败的类别；成功、不交给 AI 的（原因在 Output.Withheld）与按规则不执行的为空
func (r toolReturn) errorKind() string {
	var notRun *notRunError
	if r.Err == nil || r.Output.Withheld != nil || errors.As(r.Err, &notRun) {
		return ""
	}
	return toolErrorType(r.Err)
}

// notRunError 按这种用法的规则不执行一个调用（不是出错）
type notRunError struct{ text string }

func (e *notRunError) Error() string { return e.text }

// errStoppedBefore 轮到这个调用之前就停下了；包着上下文结束的原因
var errStoppedBefore = errors.New("没有执行：在这一步之前就停下了")

// loopResult 循环的结果
type loopResult struct {
	End AnalyzeEnd // 为什么停（每一种结束都有）
	// Text 最后一次问模型时它写的文字
	Text string
	// Executed 真正执行了几次（交给执行器的）；Requested 模型一共提了几次（含没执行的）
	Executed  int
	Requested int
}

// run 从 messages 问起，直到收尾。出错时结果照样返回（已经做了的部分）
func (l *toolLoop) run(ctx context.Context, messages []llm.Message) (*loopResult, error) {
	out := &loopResult{}
	for round := 1; round <= l.maxRounds; round++ {
		req := &llm.Request{SystemPrompt: l.systemPrompt, Messages: messages, Tools: l.tools, Thinking: l.thinking}
		if round >= l.closing && len(l.tools) > 0 {
			req.ToolChoice = l.closingChoice
		}
		if !l.flow.fit(round, req) {
			out.End = EndInputBudget
			return out, nil
		}
		res, err := l.model.ask(ctx, req, func(text string) { l.flow.onText(round, text) })
		if err != nil {
			out.End = EndModelError
			return out, fmt.Errorf("第 %d 轮 %w", round, err)
		}
		out.Text = res.Text
		out.Requested += len(res.ToolCalls)
		if end := endOfStop(res.FinishReason); end != "" {
			out.End = end
			return out, nil
		}

		turn := llm.Message{Role: "assistant", Content: res.Text, ToolCalls: res.ToolCalls, ProviderTurn: res.ProviderTurn} // 整轮回答原样带回（如 Claude 的思考块）
		if len(res.ToolCalls) == 0 {
			followUp, end := l.flow.noCalls(round, res.Text)
			if followUp == "" {
				out.End = end
				return out, nil
			}
			if res.Text != "" {
				messages = append(messages, turn)
			}
			messages = append(messages, llm.Message{Role: "user", Content: followUp})
			continue
		}

		capped := round < l.closing && len(res.ToolCalls) > MaxToolCallsPerRound
		if capped {
			turn.ToolCalls = res.ToolCalls[:MaxToolCallsPerRound]
		}
		if out.End = l.flow.toolTurn(ctx, round, res.Text, turn.ToolCalls, capped); out.End != "" {
			return out, nil
		}
		messages = append(messages, turn)
		inResult, asUser := l.flow.hint(round)
		for i, call := range turn.ToolCalls {
			r := l.handle(ctx, round, call)
			if r.Ran {
				out.Executed++
			}
			if out.End = l.flow.returned(ctx, round, r); out.End != "" {
				l.flow.roundDone()
				return out, nil
			}
			result := r.forModel(l.maxToolResult)
			if i == len(turn.ToolCalls)-1 {
				result.Content += inResult
			}
			messages = append(messages, llm.Message{Role: "tool", ToolResult: result})
		}
		l.flow.roundDone()
		if asUser != "" {
			messages = append(messages, llm.Message{Role: "user", Content: asUser})
		}
	}
	out.End = l.flow.exhausted()
	return out, nil
}

// handle 处理一个调用：能执行就执行，不能执行也给出一个结果
func (l *toolLoop) handle(ctx context.Context, round int, call llm.ToolCall) toolReturn {
	l.flow.calling(ctx, round, call)
	r := toolReturn{Call: call}
	switch stopped, refused := ctx.Err(), l.flow.admit(round, call); {
	case stopped != nil:
		r.Err = fmt.Errorf("%w: %w", errStoppedBefore, stopped)
	case refused != nil:
		r.Err = refused
	default:
		r.Ran = true
		r.Output, r.Err = l.exec(ctx, &call)
		r.Queried = !r.Output.Receipt
	}
	var held *toolbase.WithheldError
	switch {
	case r.Err == nil:
		r.Text = r.Output.Text
	case errors.As(r.Err, &held):
		// 不交给 AI（没有执行）：模型拿到哪一类没交出、改看什么；存库与步骤里是占位（带要的权限与档）
		r.Text = held.Error()
		w := held.Withheld
		r.Queried = false
		r.Output = toolOutput{Access: held.Access, Label: held.Label, Withheld: &w}
	default:
		r.Text = l.flow.failureText(r.Err)
		if errors.Is(r.Err, errStoppedBefore) {
			r.Text = errStoppedBefore.Error()
		}
		r.Output = toolOutput{Access: toolkit.Access{Sensitivity: toolkit.S0Shape}, Keep: toolbase.Retention{Store: true}}
	}
	return r
}
