package ai

import (
	"context"
	"errors"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master_v2/ai/llm"
)

// scriptedLLM 按轮次返回预设响应，并记下每轮收到的请求
type scriptedLLM struct {
	rounds   [][]*llm.Chunk
	requests []*llm.Request
}

func (s *scriptedLLM) ChatStream(_ context.Context, req *llm.Request) (<-chan *llm.Chunk, error) {
	cp := *req
	cp.Messages = append([]llm.Message(nil), req.Messages...)
	s.requests = append(s.requests, &cp)
	i := len(s.requests) - 1
	if i >= len(s.rounds) {
		return nil, errors.New("unexpected extra round")
	}
	ch := make(chan *llm.Chunk, len(s.rounds[i]))
	for _, c := range s.rounds[i] {
		ch <- c
	}
	close(ch)
	return ch, nil
}

func (s *scriptedLLM) Close() error { return nil }

func text(s string) *llm.Chunk { return &llm.Chunk{Type: llm.ChunkText, Content: s} }
func call(id, name string) *llm.Chunk {
	return &llm.Chunk{Type: llm.ChunkToolCall, ToolCall: &llm.ToolCall{ID: id, Name: name, Params: "{}"}}
}
func done(in, out int) *llm.Chunk {
	return &llm.Chunk{Type: llm.ChunkDone, Usage: &llm.Usage{InputTokens: in, OutputTokens: out}}
}

func runLoop(t *testing.T, client llm.LLMClient, maxRounds int) (*loopOutcome, error) {
	t.Helper()
	exec := func(_ context.Context, tc *llm.ToolCall) (string, error) { return "result of " + tc.Name, nil }
	return runToolLoop(context.Background(), client, exec, loopParams{
		SystemPrompt: "sys", UserPrompt: "analyze incident", MaxRounds: maxRounds,
		Tools: []llm.ToolDefinition{{Name: "get_events"}}, MaxToolResult: 1000,
	})
}

// ③ 第 1 轮零 tool call → 追加取证提示重试一次；重试轮正常取证后收尾
func TestRunToolLoop_FirstRoundNoToolCallRetriesWithEvidenceHint(t *testing.T) {
	llmc := &scriptedLLM{rounds: [][]*llm.Chunk{
		{text(`{"summary":"guess"}`), done(10, 5)},                    // 第 1 轮：直接给结论
		{text("let me check"), call("c1", "get_events"), done(20, 5)}, // 重试：去取证
		{text(`{"summary":"OOM"}`), done(30, 8)},                      // 基于证据收尾
	}}
	out, err := runLoop(t, llmc, 8)
	if err != nil {
		t.Fatal(err)
	}
	if out.Response != `{"summary":"OOM"}` || out.ToolCalls != 1 {
		t.Errorf("out = %+v", out)
	}
	if out.InputTokens != 60 || out.OutputTokens != 18 {
		t.Errorf("tokens 应累计全部轮次：%d / %d", out.InputTokens, out.OutputTokens)
	}
	retry := llmc.requests[1].Messages
	last := retry[len(retry)-1]
	if last.Role != "user" || !strings.Contains(last.Content, evidenceReminderMarker) {
		t.Errorf("重试轮应追加取证提示，末条消息 = %+v", last)
	}
}

// 重试后仍零 tool call → 接受该结论（不硬性禁止收尾），且只重试一次
func TestRunToolLoop_RetriesAtMostOnce(t *testing.T) {
	llmc := &scriptedLLM{rounds: [][]*llm.Chunk{
		{text("first"), done(1, 1)},
		{text(`{"summary":"no evidence needed: cluster empty"}`), done(1, 1)},
	}}
	out, err := runLoop(t, llmc, 8)
	if err != nil {
		t.Fatal(err)
	}
	if len(llmc.requests) != 2 || out.Response != `{"summary":"no evidence needed: cluster empty"}` {
		t.Errorf("rounds=%d out=%+v", len(llmc.requests), out)
	}
}

// 已经取过证之后的零 tool call 是正常收尾，不触发提示
func TestRunToolLoop_NoReminderAfterEvidence(t *testing.T) {
	llmc := &scriptedLLM{rounds: [][]*llm.Chunk{
		{call("c1", "get_events"), done(1, 1)},
		{text("final"), done(1, 1)},
	}}
	out, err := runLoop(t, llmc, 8)
	if err != nil || out.Response != "final" || len(llmc.requests) != 2 {
		t.Errorf("out=%+v err=%v rounds=%d", out, err, len(llmc.requests))
	}
}

// 只剩一轮时（maxRounds=1）没有重试余地，直接收尾
func TestRunToolLoop_NoRetryWhenNoRoundsLeft(t *testing.T) {
	llmc := &scriptedLLM{rounds: [][]*llm.Chunk{{text("only"), done(1, 1)}}}
	out, err := runLoop(t, llmc, 1)
	if err != nil || out.Response != "only" {
		t.Errorf("out=%+v err=%v", out, err)
	}
}

// 流出错 → 返回错误，而不是把半截文本当成「正常结束」的报告
func TestRunToolLoop_StreamErrorIsNotTreatedAsDone(t *testing.T) {
	llmc := &scriptedLLM{rounds: [][]*llm.Chunk{
		{text(`{"summ`), {Type: llm.ChunkError, Error: errors.New("throttled")}},
	}}
	if _, err := runLoop(t, llmc, 8); err == nil || !strings.Contains(err.Error(), "throttled") {
		t.Errorf("err = %v", err)
	}
}

// 上一轮的整轮回答（如 Claude 的思考块）随 Done 交回，工具循环要原样带进 assistant 消息，下一轮才发得回去
func TestRunToolLoop_CarriesProviderTurnIntoNextRound(t *testing.T) {
	doneWithTurn := &llm.Chunk{Type: llm.ChunkDone, Usage: &llm.Usage{InputTokens: 10, OutputTokens: 5}, ProviderTurn: "turn-1"}
	llmc := &scriptedLLM{rounds: [][]*llm.Chunk{
		{text("let me check"), call("c1", "get_events"), doneWithTurn},
		{text(`{"summary":"OOM"}`), done(20, 5)},
	}}
	if _, err := runLoop(t, llmc, 8); err != nil {
		t.Fatal(err)
	}
	var assistant *llm.Message
	for i := range llmc.requests[1].Messages {
		if m := &llmc.requests[1].Messages[i]; m.Role == "assistant" {
			assistant = m
		}
	}
	if assistant == nil || assistant.ProviderTurn != "turn-1" {
		t.Errorf("第 2 轮请求里的 assistant 消息应带上第 1 轮的 ProviderTurn: %+v", assistant)
	}
}

// 交报告的工具：参数不合法时把错误交回、模型改了再交；交成功即收尾，同一轮排在它之后的调用不执行；最后一轮只给它
func TestRunToolLoop_FinishTool(t *testing.T) {
	finish := llm.ToolDefinition{Name: "submit_report"}
	llmc := &scriptedLLM{rounds: [][]*llm.Chunk{
		{call("c1", "get_events"), done(10, 5)},
		{call("c2", "submit_report"), done(20, 5)},                           // 参数不合法
		{call("c3", "submit_report"), call("c4", "get_events"), done(30, 5)}, // 交成功
	}}
	submits, executed := 0, []string{}
	exec := func(_ context.Context, tc *llm.ToolCall) (string, error) {
		executed = append(executed, tc.ID)
		if tc.Name == "submit_report" {
			submits++
			if submits == 1 {
				return "", errors.New("参数不合法：缺 rootCause")
			}
			return "已收到", nil
		}
		return "ok", nil
	}
	out, err := runToolLoop(context.Background(), llmc, exec, loopParams{
		SystemPrompt: "sys", UserPrompt: "u", MaxRounds: 8, Finish: &finish,
		Tools: []llm.ToolDefinition{{Name: "get_events"}, finish}, MaxToolResult: 1000,
	})
	if err != nil || !out.Finished || out.Rounds != 3 || strings.Join(executed, ",") != "c1,c2,c3" {
		t.Fatalf("finished=%v rounds=%d executed=%v err=%v", out.Finished, out.Rounds, executed, err)
	}
	if last := llmc.requests[2].Messages; last[len(last)-1].ToolResult == nil || !last[len(last)-1].ToolResult.IsError {
		t.Errorf("不合法的报告要把错误交回模型")
	}

	// 每一轮的工具清单都一样（中途换清单会让之前的思考块失效）；最后一轮只执行交报告的工具，别的不执行、再给一轮
	tools := []llm.ToolDefinition{{Name: "get_events"}, finish}
	executed = nil
	execOK := func(_ context.Context, tc *llm.ToolCall) (string, error) {
		executed = append(executed, tc.ID)
		return "ok", nil
	}
	llmc = &scriptedLLM{rounds: [][]*llm.Chunk{
		{call("c1", "get_events"), done(1, 1)},
		{call("c2", "get_events"), done(1, 1)}, // 最后一轮还想取证：不执行
		{call("c3", "submit_report"), done(1, 1)},
	}}
	out, _ = runToolLoop(context.Background(), llmc, execOK, loopParams{SystemPrompt: "sys", UserPrompt: "u", MaxRounds: 2, Finish: &finish, Tools: tools, MaxToolResult: 1000})
	for i, req := range llmc.requests {
		if len(req.Tools) != 2 {
			t.Errorf("第 %d 轮的工具清单变了：%+v", i+1, req.Tools)
		}
	}
	if !out.Finished || out.Rounds != 3 || strings.Join(executed, ",") != "c1,c3" {
		t.Errorf("最后一轮不执行取证、补一轮交报告：finished=%v rounds=%d executed=%v", out.Finished, out.Rounds, executed)
	}
	if last := llmc.requests[2].Messages; !last[len(last)-1].ToolResult.IsError {
		t.Error("没执行的调用要告诉模型")
	}

	// 补的那一轮还不交：按轮次用尽收尾，不再往下
	executed = nil
	llmc = &scriptedLLM{rounds: [][]*llm.Chunk{
		{call("c1", "get_events"), done(1, 1)},
		{call("c2", "get_events"), done(1, 1)},
		{call("c3", "get_events"), done(1, 1)},
		{call("c4", "submit_report"), done(1, 1)},
	}}
	out, _ = runToolLoop(context.Background(), llmc, execOK, loopParams{SystemPrompt: "sys", UserPrompt: "u", MaxRounds: 2, Finish: &finish, Tools: tools, MaxToolResult: 1000})
	if out.Finished || out.Rounds != 3 || len(llmc.requests) != 3 || strings.Join(executed, ",") != "c1" {
		t.Errorf("至多补一轮：finished=%v rounds=%d requests=%d executed=%v", out.Finished, out.Rounds, len(llmc.requests), executed)
	}
}

// 每轮工具执行完通知一次（含交报告的那一轮），与最后返回的步骤一致
func TestRunToolLoop_OnStepPerRound(t *testing.T) {
	finish := llm.ToolDefinition{Name: "submit_report"}
	llmc := &scriptedLLM{rounds: [][]*llm.Chunk{
		{call("c1", "get_events"), call("c2", "get_logs"), done(1, 1)},
		{call("c3", "submit_report"), done(1, 1)},
	}}
	var seen []AnalyzeStep
	out, err := runToolLoop(context.Background(), llmc, func(context.Context, *llm.ToolCall) (string, error) { return "ok", nil }, loopParams{
		SystemPrompt: "sys", UserPrompt: "u", MaxRounds: 8, Finish: &finish,
		Tools: []llm.ToolDefinition{{Name: "get_events"}, {Name: "get_logs"}, finish}, MaxToolResult: 1000,
		OnStep: func(st AnalyzeStep) { seen = append(seen, st) },
	})
	if err != nil || !out.Finished {
		t.Fatalf("finished=%v err=%v", out.Finished, err)
	}
	if len(seen) != 2 || len(seen[0].ToolCalls) != 2 || seen[1].ToolCalls[0].Tool != "submit_report" {
		t.Fatalf("通知的步骤：%+v", seen)
	}
	if len(out.Steps) != len(seen) {
		t.Errorf("返回 %d 轮，通知 %d 轮", len(out.Steps), len(seen))
	}
}

// 有交报告的工具时，第 1 轮没调工具追加的取证提示叫它「说明原因后用交报告的工具交」，不再叫它直接输出报告（输出文字就算没交）
func TestRunToolLoop_EvidenceReminderAsksForFinishTool(t *testing.T) {
	finish := &llm.ToolDefinition{Name: "submit_report"}
	llmc := &scriptedLLM{rounds: [][]*llm.Chunk{
		{text("看起来是内存不够"), done(1, 1)},
		{&llm.Chunk{Type: llm.ChunkToolCall, ToolCall: &llm.ToolCall{ID: "c1", Name: "submit_report", Params: "{}"}}, done(1, 1)},
	}}
	exec := func(_ context.Context, tc *llm.ToolCall) (string, error) { return "ok", nil }
	out, err := runToolLoop(context.Background(), llmc, exec, loopParams{
		SystemPrompt: "sys", UserPrompt: "analyze", MaxRounds: 8,
		Tools: []llm.ToolDefinition{{Name: "get_events"}, *finish}, MaxToolResult: 1000, Finish: finish,
	})
	if err != nil || !out.Finished {
		t.Fatalf("out=%+v err=%v", out, err)
	}
	msgs := llmc.requests[1].Messages
	reminder := msgs[len(msgs)-1].Content
	if !strings.Contains(reminder, evidenceReminderMarker) || !strings.Contains(reminder, "submit_report") || strings.Contains(reminder, "直接输出最终报告") {
		t.Errorf("取证提示要叫它用 submit_report 交：%q", reminder)
	}
	// 没有交报告工具的循环照旧
	llmc = &scriptedLLM{rounds: [][]*llm.Chunk{{text("first"), done(1, 1)}, {text("final"), done(1, 1)}}}
	if _, err := runLoop(t, llmc, 8); err != nil {
		t.Fatal(err)
	}
	if m := llmc.requests[1].Messages; !strings.Contains(m[len(m)-1].Content, "直接输出最终报告") {
		t.Errorf("没有交报告工具时仍叫它输出报告：%q", m[len(m)-1].Content)
	}
}
