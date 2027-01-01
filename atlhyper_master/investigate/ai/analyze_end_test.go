package ai

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/llm"
)

func doneWith(reason llm.FinishReason) *llm.Chunk {
	return &llm.Chunk{Type: llm.ChunkDone, Usage: &llm.Usage{InputTokens: 7, OutputTokens: 3}, FinishReason: reason}
}

// 调查循环的每一种结束都落到 AnalyzeEnds 里的一个；流不以完成或错误结束时算出错
func TestRunToolLoop_EveryEndIsOneEnum(t *testing.T) {
	rejectFirst := func() toolExecFunc {
		n := 0
		return textExec(func(_ context.Context, tc *llm.ToolCall) (string, error) {
			if tc.Name == "submit_report" {
				n++
				if n == 1 {
					return "", errors.New("参数不合法")
				}
				return "已收到", nil
			}
			return "evidence-" + tc.ID, nil
		})
	}
	alwaysReject := textExec(func(_ context.Context, tc *llm.ToolCall) (string, error) {
		if tc.Name == "submit_report" {
			return "", &toolkit.ParamIssuesError{Issues: []toolkit.ParamIssue{{Field: "summary", Category: toolkit.IssueEmpty, Section: "summary"}}}
		}
		return "ok", nil
	})
	var executed []string
	cases := []struct {
		name   string
		rounds [][]*llm.Chunk
		exec   toolExecFunc
		max    int
		want   AnalyzeEnd
		errOK  bool
	}{
		{"交上了", [][]*llm.Chunk{{call("c1", "submit_report"), done(1, 1)}}, markerExec(&executed), 8, EndSubmitted, false},
		{"退回后改对交上", [][]*llm.Chunk{{call("c1", "submit_report"), done(1, 1)}, {call("c2", "submit_report"), done(1, 1)}}, rejectFirst(), 8, EndSubmitted, false},
		{"只写文字没交", [][]*llm.Chunk{{text("a"), done(1, 1)}, {text("b"), done(1, 1)}}, markerExec(&executed), 8, EndNoReport, false},
		{"交了都被退回", [][]*llm.Chunk{{call("c1", "submit_report"), done(1, 1)}, {call("c2", "submit_report"), done(1, 1)}}, alwaysReject, 2, EndReportRejected, false},
		{"轮次用尽没交", [][]*llm.Chunk{{call("c1", "get_events"), done(1, 1)}}, markerExec(&executed), 1, EndNoReport, false},
		{"输出到上限被截断", [][]*llm.Chunk{{call("c1", "submit_report"), doneWith(llm.FinishLength)}}, markerExec(&executed), 8, EndOutputTruncated, false},
		{"被安全审核拦下", [][]*llm.Chunk{{call("c1", "submit_report"), doneWith(llm.FinishContentFilter)}}, markerExec(&executed), 8, EndContentFiltered, false},
		{"流没收尾", [][]*llm.Chunk{{text("half")}}, markerExec(&executed), 8, EndModelError, true},
		{"流出错", [][]*llm.Chunk{{&llm.Chunk{Type: llm.ChunkError, Error: errors.New("boom")}}}, markerExec(&executed), 8, EndModelError, true},
	}
	for _, c := range cases {
		executed = nil
		out, err := runToolLoop(context.Background(), &scriptedLLM{rounds: c.rounds}, c.exec, func() loopParams {
			p := seenLoopParams()
			p.MaxRounds = c.max
			return p
		}())
		if (err != nil) != c.errOK {
			t.Errorf("%s：err=%v", c.name, err)
		}
		if out == nil || out.End != c.want || !slices.Contains(AnalyzeEnds, out.End) {
			t.Errorf("%s：结束原因 %v，要 %v", c.name, out, c.want)
		}
	}
}

// 截断或被拦下的那一轮：工具一个都不执行、报告不收（哪怕交报告的参数解析得出来）；用量照记
func TestRunToolLoop_TruncatedOrFilteredRoundRunsNothing(t *testing.T) {
	for _, reason := range []llm.FinishReason{llm.FinishLength, llm.FinishContentFilter} {
		var executed []string
		llmc := &scriptedLLM{rounds: [][]*llm.Chunk{{call("c1", "get_events"), call("c2", "submit_report"), doneWith(reason)}}}
		out, err := runToolLoop(context.Background(), llmc, markerExec(&executed), seenLoopParams())
		if err != nil || out.Finished || len(executed) != 0 || out.InputTokens != 7 || len(llmc.requests) != 1 {
			t.Errorf("%s：finished=%v executed=%v tokens=%d requests=%d err=%v", reason, out.Finished, executed, out.InputTokens, len(llmc.requests), err)
		}
	}
	// 阳性对照：正常停（tool_calls / stop / 没给原因）照旧执行与收报告
	for _, reason := range []llm.FinishReason{llm.FinishToolCalls, llm.FinishStop, ""} {
		var executed []string
		llmc := &scriptedLLM{rounds: [][]*llm.Chunk{{call("c1", "submit_report"), doneWith(reason)}}}
		out, err := runToolLoop(context.Background(), llmc, markerExec(&executed), seenLoopParams())
		if err != nil || !out.Finished || out.End != EndSubmitted {
			t.Errorf("%q：finished=%v end=%v err=%v", reason, out.Finished, out.End, err)
		}
	}
}

// 结束原因与失败错误一一对应：交上了没有错；其余各有自己的错误（错误码一处定义）
func TestAnalyzeResult_EndError(t *testing.T) {
	want := map[AnalyzeEnd]string{
		EndSubmitted: "", EndAnswered: "", EndNoReport: CodeNoReport, EndReportRejected: CodeReportRejected,
		EndOutputTruncated: CodeOutputTruncated, EndContentFiltered: CodeRefused, EndInputBudget: CodeInputBudget,
	}
	for _, end := range AnalyzeEnds {
		if end == EndModelError {
			continue // 出错时 Analyze 直接返回那个错误
		}
		code, ok := want[end]
		if !ok {
			t.Errorf("%s 没有对应的错误码", end)
			continue
		}
		if got := ErrorCode((&AnalyzeResult{End: end, ReportRejections: 1}).EndError()); got != code {
			t.Errorf("%s → %q，要 %q", end, got, code)
		}
	}
}

// 总输入预算：已知窗口时，下一轮的请求估出来放不下就不发，按「预算用尽」结束；窗口未知时不限
func TestRunToolLoop_InputBudget(t *testing.T) {
	big := strings.Repeat("数据", 1500) // 一份 3000 字的结果
	exec := textExec(func(_ context.Context, tc *llm.ToolCall) (string, error) {
		if tc.Name == "submit_report" {
			return "已收到", nil
		}
		return big, nil
	})
	rounds := [][]*llm.Chunk{}
	for i := 0; i < 6; i++ {
		id := string(rune('a' + i))
		rounds = append(rounds, []*llm.Chunk{call("e1"+id, "get_events"), call("e2"+id, "get_events"), call("e3"+id, "get_events"), done(1, 1)})
	}
	rounds = append(rounds, []*llm.Chunk{call("s", "submit_report"), done(1, 1)})

	p := seenLoopParams()
	p.ContextWindow = 8192
	p.MaxToolResult = toolResultMaxLen(p.ContextWindow)
	llmc := &scriptedLLM{rounds: rounds}
	out, err := runToolLoop(context.Background(), llmc, exec, p)
	if err != nil || out.End != EndInputBudget || out.Finished {
		t.Fatalf("8K 窗口：end=%v finished=%v err=%v", out.End, out.Finished, err)
	}
	limit := inputBudget(p.ContextWindow)
	for i, req := range llmc.requests {
		if got := estimateRequestTokens(req); got > limit {
			t.Errorf("第 %d 轮发出的请求估 %d，超过预算 %d", i+1, got, limit)
		}
	}
	if len(llmc.requests) >= len(rounds) {
		t.Errorf("8K 窗口不该跑完 %d 轮", len(llmc.requests))
	}

	// 阳性对照：大窗口与未知窗口跑完交上
	for _, window := range []int{131072, 0} {
		p.ContextWindow = window
		out, err = runToolLoop(context.Background(), &scriptedLLM{rounds: rounds}, exec, p)
		if err != nil || out.End != EndSubmitted {
			t.Errorf("窗口 %d：end=%v err=%v", window, out.End, err)
		}
	}

	// 第一轮就放不下：一次也不发、不记用量
	p.ContextWindow = 2048
	p.UserPrompt = strings.Repeat("长", 6000)
	llmc = &scriptedLLM{rounds: rounds}
	out, err = runToolLoop(context.Background(), llmc, exec, p)
	if err != nil || out.End != EndInputBudget || len(llmc.requests) != 0 || out.InputTokens != 0 {
		t.Errorf("第一轮放不下：end=%v requests=%d err=%v", out.End, len(llmc.requests), err)
	}
}
