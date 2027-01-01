package ai

import (
	"context"
	"errors"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/shared/scrub"
)

// 一次提问最多问几次模型：maxToolRounds 轮可以调工具，之后只要结论；结论那一次仍要调工具时回它「已用完」、再要一次（至多一次）
const (
	chatClosing   = maxToolRounds + 1
	chatMaxRounds = chatClosing + 1
)

// chatFlow 对话的循环：文字与每一步流给页面，各轮与工具结果落库；某轮不调工具即回答完
type chatFlow struct {
	s         *aiServiceImpl
	ch        chan<- *ChatChunk
	clusterID string
	convID    int64
	window    *ContextManager
	question  int // 这次提问在请求消息里的下标：之前的是历史，放不下时可以丢
	maxStored int // 工具结果存库的字符上限（与交给模型的相同）

	notSaved  bool // 这一次有没存进库的（提问、带工具调用的各轮、工具结果、最终回答）
	turnSaved bool // 正在处理的这一轮（带工具调用的助手消息）存上了
	rounds    int  // 调了工具的轮次
	calls     int  // 这些轮里要处理的调用数
	// cited 成功的调用查过的对象（按先后），回答结束时取成「引用的数据」
	cited []toolkit.Ref
}

// fit 放不下时从最旧的一问一答丢起，丢了就告诉页面。这次提问自己就放不下时照发，由提供商报错
func (f *chatFlow) fit(round int, req *llm.Request) bool {
	total := len(req.Messages)
	if f.window.FitRequest(req, f.question) {
		log.Warn("上下文超限，已按轮裁剪历史消息", "conv", f.convID, "original", total, "fitted", len(req.Messages), "contextWindow", f.window.contextWindow)
		f.ch <- &ChatChunk{Type: "notice", Round: round, Notice: NoticeHistoryTrimmed}
	}
	return true
}

func (f *chatFlow) onText(round int, text string) {
	f.ch <- &ChatChunk{Type: "text", Round: round, Content: text}
}

func (f *chatFlow) noCalls(int, string) (string, AnalyzeEnd) { return "", EndAnswered }

func (f *chatFlow) toolTurn(ctx context.Context, round int, text string, calls []llm.ToolCall, capped bool) AnalyzeEnd {
	if round == chatMaxRounds {
		return EndNoAnswer // 回了「已用完」之后仍只要调工具：没有结论（写出的文字照存，页面标明没有结论）
	}
	if round < chatClosing {
		f.rounds++
		f.calls += len(calls)
	}
	if capped {
		f.ch <- &ChatChunk{Type: "notice", Round: round, Notice: NoticeToolCallsCapped}
	}
	// 先存带调用的助手消息、再存它的结果：读回时才成对
	f.turnSaved = f.saved(f.s.persistAssistantWithToolCalls(context.WithoutCancel(ctx), f.convID, text, calls))
	return ""
}

func (f *chatFlow) calling(ctx context.Context, round int, call llm.ToolCall) {
	f.ch <- &ChatChunk{Type: "tool_call", Round: round, CallID: call.ID, Tool: call.Name, Params: call.Params, Target: f.s.callTarget(ctx, f.clusterID, call.Params)}
}

// admit 工具轮次用完之后一个都不执行
func (f *chatFlow) admit(round int, _ llm.ToolCall) error {
	if round >= chatClosing {
		return errToolRoundsSpent
	}
	return nil
}

func (f *chatFlow) failureText(err error) string {
	if errors.Is(err, errToolRoundsSpent) {
		return err.Error()
	}
	return fmt.Sprintf("Tool 执行失败: %v", err)
}

// returned 结果流给页面、按留存策略落库（凭据档只存占位）
func (f *chatFlow) returned(ctx context.Context, round int, r toolReturn) AnalyzeEnd {
	now := time.Now()
	chunk := &ChatChunk{Type: "tool_result", Round: round, CallID: r.Call.ID, Tool: r.Call.Name, Content: clipToolResult(r.Text, 4000),
		IsError: r.Err != nil, ErrorKind: r.errorKind(), Withheld: r.Output.Withheld}
	var stored *toolbase.Stored
	switch res := r.Output.Result; {
	case r.Output.Withheld != nil:
		stored = &toolbase.Stored{Access: r.Output.Access, Label: r.Output.Label, Withheld: r.Output.Withheld, CreatedAt: now}
	case res != nil:
		f.cited = append(f.cited, res.Refs...)
		// 带图的结果：图推给前端，模型只拿到那一句；存不存照留存策略
		if len(res.Figure) > 0 {
			f.ch <- &ChatChunk{Type: "figure", Round: round, CallID: r.Call.ID, Tool: r.Call.Name, Figure: res.Figure}
		}
		chunk.Redacted, chunk.Narrowed = scrub.Total(res.Redactions), res.Narrowed.OrNil()
		st := res.Stored(now)
		st.Content = clipToolResult(st.Content, f.maxStored)
		stored = &st
	}
	f.ch <- chunk
	if f.turnSaved { // 它的调用没存上时结果也不存：找不到调用的结果读回时用不上
		f.saved(f.s.persistToolResultMessage(context.WithoutCancel(ctx), f.convID, r.result(f.maxStored), stored))
	}
	return ""
}

func (f *chatFlow) roundDone() {}

// hint 接在最后一条工具结果后面（只在这次请求里，不落库；系统提示词保持逐字不变）。收尾之后不再说：回的就是「已用完」
func (f *chatFlow) hint(round int) (string, string) {
	if round >= chatClosing {
		return "", ""
	}
	return roundBudgetHint(maxToolRounds - round), ""
}

func (f *chatFlow) exhausted() AnalyzeEnd { return EndNoAnswer }

// saved 一次落库的结果：失败记进 notSaved
func (f *chatFlow) saved(err error) bool {
	if err != nil {
		f.notSaved = true
	}
	return err == nil
}

// toolBudgetSpent 轮次用尽后模型仍调工具时回给它的话（不执行）
const toolBudgetSpent = "工具调用次数已用完，这次调用没有执行。请根据已获取的信息直接给出结论。"

var errToolRoundsSpent error = &notRunError{toolBudgetSpent}

// roundBudgetHint 附在一轮最后一条工具结果上的轮次预算
func roundBudgetHint(remaining int) string {
	if remaining <= 0 {
		return "\n\n[系统提示] 工具调用次数已用完。请根据已获取的信息给出分析结论，不要再调用工具。"
	}
	return fmt.Sprintf("\n\n[系统提示] 你还有 %d 次工具调用机会（每次可并行调用多个工具），请在用完前完成分析。", remaining)
}
