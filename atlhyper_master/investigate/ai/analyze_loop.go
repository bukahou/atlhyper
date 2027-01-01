// atlhyper_master_v2/ai/analyze_loop.go
// 调查（深度分析、复盘起草）的工具循环：共同的部分在 tool_loop.go，这里是调查自己的（与 Provider / 预算 / 存储解耦，便于测试）
package ai

import (
	"context"
	"errors"
	"fmt"

	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/llm"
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

// finishOnlyReminder 只交结果的那种用法里模型只写了文字
func finishOnlyReminder(finish string) string {
	return fmt.Sprintf("[系统提示] 只写文字不算交上：请调用 %s 把结果按它的字段交上来。", finish)
}

// loopParams 循环参数
type loopParams struct {
	SystemPrompt  string
	UserPrompt    string
	MaxRounds     int
	Tools         []llm.ToolDefinition
	MaxToolResult int
	// Finish 交报告的工具（在 Tools 里）：调用成功即收尾；收尾的几轮只能调它。为 nil 时按「某轮不调工具」收尾
	Finish *llm.ToolDefinition
	// FinishOnly 没有查东西的工具，从第一轮起就只交结果（要有 Finish）
	FinishOnly bool
	// Thinking 各轮要多强的思考；零值 = 模型默认
	Thinking llm.ThinkingLevel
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
	Rounds   int        // 问过几次模型
	// ToolCalls 真正执行了几次（交给执行器的：成功、失败、不交给 AI 的都算）；RequestedCalls 模型一共提了几次
	// （含超过每轮上限的、收尾轮里不执行的、交报告成功之后没执行的、没收下的那次交报告）
	ToolCalls      int
	RequestedCalls int
	llm.Usage      // 各轮合计
	Steps          []AnalyzeStep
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
	if p.FinishOnly {
		return 1
	}
	return p.MaxRounds - closingRounds(p.MaxRounds) + 1
}

// runToolLoop 调查的一次循环，轮数不超过 MaxRounds。在共同的规则（toolLoop）之外：
//   - 某轮零 tool call → 视为最终报告收尾；例外：第 1 轮零 tool call 且仍有余轮 → 追加取证提示重试一次（至多一次）
//   - 有交报告的工具时：它调用成功即收尾（同一轮里排在它之后的调用不执行）；参数不合法时把错误交回去，模型改了再交。
//     同一轮里排在它前面的取证执行过了时不收：报告只能用模型交报告时已经看到的结果，下一轮看过再交（收尾的几轮取证不执行，不会遇到）
//   - 收尾的几轮用 ToolChoice 要求只调交报告的工具（没有交报告的工具时最后一轮不许调工具），别的调用回「不再执行」
//   - 剩余轮次的提示作为一条用户消息跟在工具结果后面（⛔ 不夹在工具结果里：模型会把工具结果里的指令当成数据）
//   - 已知上下文窗口时每轮发之前估整次请求（系统提示词、消息、工具定义），放不下就不发，按「预算用尽」结束
func runToolLoop(ctx context.Context, client llm.LLMClient, exec toolExecFunc, p loopParams) (*loopOutcome, error) {
	flow := &reportFlow{p: p, closing: closingFrom(p)}
	meter := &modelMeter{client: client}
	choice := llm.ToolChoice{Mode: llm.ToolChoiceNone}
	if p.Finish != nil {
		choice = llm.RequireTool(p.Finish.Name)
	}
	loop := &toolLoop{model: meter, exec: exec, flow: flow, systemPrompt: p.SystemPrompt, tools: p.Tools, thinking: p.Thinking,
		maxToolResult: p.MaxToolResult, maxRounds: p.MaxRounds, closing: flow.closing, closingChoice: choice}
	res, err := loop.run(ctx, []llm.Message{{Role: "user", Content: p.UserPrompt}})
	return &loopOutcome{
		End: res.End, Response: flow.response, Finished: res.End == EndSubmitted,
		Rounds: meter.asked, ToolCalls: res.Executed, RequestedCalls: res.Requested, Usage: meter.usage,
		Steps: flow.steps, ReportRejections: flow.rejections, LastReportIssues: flow.lastIssues,
	}, err
}

// reportFlow 调查的循环：每轮记一步，以交报告的工具收尾
type reportFlow struct {
	p        loopParams
	closing  int
	reminded bool // 取证提示已经给过
	response string

	step         AnalyzeStep // 正在处理的这一轮
	fresh        bool        // 这一轮已经执行过取证：结果模型还没看到
	partRejected bool        // 这一轮先交的部分被退回了：退回的原因模型还没看到

	steps      []AnalyzeStep
	rejections int
	lastIssues []toolkit.ParamIssue
}

func (f *reportFlow) fit(_ int, req *llm.Request) bool {
	return !overInputBudget(f.p.ContextWindow, req)
}

func (f *reportFlow) onText(int, string) {}

// noCalls 第 1 轮就直接下结论 → 提醒先取证，重试一次；只交结果的（不能强制选工具的型号会只写文字）→ 提醒用工具交，重试一次；
// 其余按没交报告（或那段文字就是结果）收尾
func (f *reportFlow) noCalls(round int, text string) (string, AnalyzeEnd) {
	if f.p.FinishOnly && !f.reminded && round < f.p.MaxRounds {
		f.reminded = true
		return finishOnlyReminder(f.p.Finish.Name), ""
	}
	if round == 1 && !f.reminded && round < f.closing && len(f.p.Tools) > 0 {
		f.reminded = true
		return evidenceReminder(f.p.Finish), ""
	}
	f.response = text
	return "", f.exhausted()
}

func (f *reportFlow) toolTurn(_ context.Context, round int, text string, _ []llm.ToolCall, _ bool) AnalyzeEnd {
	f.step = AnalyzeStep{Round: round, Thinking: text}
	f.fresh, f.partRejected = false, false
	return ""
}

func (f *reportFlow) calling(context.Context, int, llm.ToolCall) {}

func (f *reportFlow) isFinish(call llm.ToolCall) bool {
	return f.p.Finish != nil && call.Name == f.p.Finish.Name
}

func (f *reportFlow) admit(round int, call llm.ToolCall) error {
	switch finish := f.isFinish(call); {
	case round >= f.closing && !finish:
		return errFinalRound
	case finish && f.fresh:
		return errFinishBeforeSeen
	case finish && f.partRejected:
		return errFinishAfterPartRejected
	}
	return nil
}

func (f *reportFlow) failureText(err error) string { return fmt.Sprintf("执行失败: %v", err) }

func (f *reportFlow) returned(_ context.Context, _ int, r toolReturn) AnalyzeEnd {
	finish := f.isFinish(r.Call)
	if r.Ran {
		switch {
		case f.p.Parts[r.Call.Name]:
			f.partRejected = f.partRejected || r.Err != nil
		case !finish:
			f.fresh = true
		}
	}
	issues := toolkit.Issues(r.Err)
	if finish && issues != nil {
		f.rejections++
		f.lastIssues = issues
	}
	if !errors.Is(r.Err, errFinishBeforeSeen) && !errors.Is(r.Err, errFinishAfterPartRejected) {
		// 没收下的那次交报告不进步骤：报告没收到，里面的改动也不算交过；模型照样拿到回执
		f.step.ToolCalls = append(f.step.ToolCalls, stepRecord(r.Call, r.Text, issues, r.Output))
	}
	if finish && r.Err == nil {
		f.response = f.step.Thinking
		return EndSubmitted
	}
	return ""
}

// roundDone 一轮记一步（交上报告的那一轮也记）
func (f *reportFlow) roundDone() {
	f.steps = append(f.steps, f.step)
	if f.p.OnStep != nil {
		f.p.OnStep(f.step)
	}
}

// hint 单独一条用户消息；最后一轮之后没有下一轮，不说
func (f *reportFlow) hint(round int) (string, string) {
	if round >= f.p.MaxRounds {
		return "", ""
	}
	return "", analyzeBudgetHint(f.p.MaxRounds-round, round+1 >= f.closing, f.p.MaxRounds-f.closing+1, f.p.Finish)
}

// exhausted 没调交报告的工具就停了：没有交报告的工具时那段文字就是结果；有时按退回过没有分没交与都被退回
func (f *reportFlow) exhausted() AnalyzeEnd {
	switch {
	case f.p.Finish == nil:
		return EndAnswered
	case f.rejections > 0:
		return EndReportRejected
	default:
		return EndNoReport
	}
}

// errFinalRound 收尾的几轮里调了交报告以外的工具：不执行，告诉模型
var errFinalRound error = &notRunError{"已到收尾，只执行交报告的工具，这个工具不再执行"}

// errFinishBeforeSeen 同一轮里先取证、再交报告：取证的结果模型还没看到，这份报告不收（不算退回），看过结果再交
var errFinishBeforeSeen error = &notRunError{"这一轮前面的查询结果你交报告时还没看到，这份报告没有收下：看完下面的结果再交（结论不变也要重交）"}

// errFinishAfterPartRejected 同一轮里先交的部分被退回、又交报告：退回的原因模型还没看到，这份报告不收（不算退回），
// 看过原因、改了那一部分再交（不再交那一部分也可以直接重交报告）
var errFinishAfterPartRejected error = &notRunError{"这一轮前面先交的部分被退回了，这份报告没有收下：看完下面退回的原因，改了那一部分重交，再交报告（不交那一部分也可以直接重交报告，结论不变也要重交）"}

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
