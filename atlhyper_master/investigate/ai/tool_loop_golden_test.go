package ai

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/store/database"
)

var updateToolLoop = flag.Bool("update-tool-loop", false, "按现在的代码重写 testdata/tool_loop.golden")

const toolLoopGolden = "testdata/tool_loop.golden"

// loopCase 一个场景：脚本 + 怎么跑
type loopCase struct {
	name   string
	script []scriptedRound
	window int
	setup  func(r *loopRig)
	run    func(t *testing.T, r *loopRig)
}

func asking(question string) func(*testing.T, *loopRig) {
	return func(t *testing.T, r *loopRig) { r.ask(t, question, 0) }
}

func analyzing(maxRounds int) func(*testing.T, *loopRig) {
	return func(t *testing.T, r *loopRig) { r.analyze(t, maxRounds, 0, nil) }
}

// 对话与调查的各种走法：发给模型的（逐字节）、流给页面的、存进库的、步骤、记的账、提供商状态都与录下的基准相同
func TestToolLoop_SameAsRecorded(t *testing.T) {
	var b strings.Builder
	for _, c := range append(chatCases(), analyzeCases()...) {
		r := &loopRig{script: c.script, window: c.window}
		synctest.Test(t, func(t *testing.T) {
			if c.setup != nil {
				c.setup(r)
			}
			r.preloaded = len(r.history)
			c.run(t, r)
		})
		fmt.Fprintf(&b, "===== %s\n%s\n", c.name, r.text())
	}
	got := b.String()
	if *updateToolLoop {
		if err := os.WriteFile(toolLoopGolden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	raw, err := os.ReadFile(toolLoopGolden)
	if err != nil {
		t.Fatal(err)
	}
	reportGoldenDiff(t, string(raw), got)
}

// reportGoldenDiff 逐场景比，说出第一处不同在哪个场景
func reportGoldenDiff(t *testing.T, want, got string) {
	t.Helper()
	if want == got {
		return
	}
	split := func(s string) (names []string, bodies map[string]string) {
		bodies = map[string]string{}
		for _, part := range strings.Split(s, "===== ")[1:] {
			name, body, _ := strings.Cut(part, "\n")
			names = append(names, name)
			bodies[name] = body
		}
		return names, bodies
	}
	_, wantBy := split(want)
	names, gotBy := split(got)
	for _, name := range names {
		w, h := strings.Split(wantBy[name], "\n"), strings.Split(gotBy[name], "\n")
		for i := 0; i < max(len(w), len(h)); i++ {
			var wl, hl string
			if i < len(w) {
				wl = w[i]
			}
			if i < len(h) {
				hl = h[i]
			}
			if wl != hl {
				t.Errorf("场景「%s」第 %d 行不同\n基准：%s\n现在：%s", name, i+1, wl, hl)
				break
			}
		}
	}
	if len(names) != len(wantBy) {
		t.Errorf("场景数：基准 %d，现在 %d", len(wantBy), len(names))
	}
}

// ==================== 对话 ====================

// pastTurns 库里已有的几问几答，每一问调过一次工具
func pastTurns(n int, size int) func(*loopRig) {
	return func(r *loopRig) {
		at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
		add := func(m database.AIMessage) {
			m.ID, m.ConversationID, m.CreatedAt = int64(len(r.history)+1), 7, at
			r.history = append(r.history, &m)
		}
		for i := 1; i <= n; i++ {
			id := fmt.Sprintf("old_%d", i)
			calls, _ := json.Marshal([]llm.ToolCall{{ID: id, Name: "look_pod", Params: `{"name":"web-0"}`}})
			result, _ := json.Marshal(llm.ToolResult{CallID: id, Name: "look_pod", Content: strings.Repeat("旧", size)})
			add(database.AIMessage{Role: "user", Content: fmt.Sprintf("第 %d 问", i)})
			add(database.AIMessage{Role: "assistant", Content: "查一下", ToolCalls: string(calls)})
			add(database.AIMessage{Role: "tool", Content: string(result), Sensitivity: "S0"})
			add(database.AIMessage{Role: "assistant", Content: fmt.Sprintf("第 %d 答", i), EndReason: string(EndAnswered)})
		}
	}
}

// lookRounds 连着 n 轮，每轮看一次 Pod
func lookRounds(n int) []scriptedRound {
	var out []scriptedRound
	for i := 1; i <= n; i++ {
		out = append(out, round(text(fmt.Sprintf("第 %d 轮", i)), toolCall(fmt.Sprintf("r%d", i), "look_pod", `{"name":"web-1"}`), usageDone(llm.FinishToolCalls, 100*i, 10, 50)))
	}
	return out
}

func answer(s string) scriptedRound { return round(text(s), usageDone(llm.FinishStop, 200, 20, 100)) }

func chatCases() []loopCase {
	waiting := round(text("问一下 Agent"), toolCall("w1", "wait_agent", `{"seconds":30}`), toolCall("w2", "look_pod", `{"name":"web-1"}`), usageDone(llm.FinishToolCalls, 100, 10, 0))
	slowText := scriptedRound{chunks: []*llm.Chunk{text("先说"), text("一半"), text("还没说完"), usageDone(llm.FinishStop, 300, 9, 0)}, pace: time.Second, known: &llm.Usage{InputTokens: 300}}
	many := []*llm.Chunk{text("一起看")}
	for i := 1; i <= 7; i++ {
		many = append(many, toolCall(fmt.Sprintf("m%d", i), "look_pod", fmt.Sprintf(`{"name":"web-%d"}`, i)))
	}
	return []loopCase{
		{name: "对话：不调工具，带着之前两问", setup: pastTurns(2, 5), script: []scriptedRound{answer("集群正常")}, run: asking("现在怎么样")},
		{name: "对话：一轮里各种结果，第二轮给结论", script: []scriptedRound{
			round(text("先查"), toolCall("c1", "look_pod", `{"name":"web-1"}`), toolCall("c2", "look_pod", `{"name":"missing"}`), toolCall("c3", "read_config", `{}`),
				toolCall("c4", "read_secret", `{}`), toolCall("c5", "show_trend", `{}`), usageDone(llm.FinishToolCalls, 1000, 50, 800)),
			answer("web-1 正常")}, run: asking("看看 web-1，地址 http://user:<REDACTED>@10.0.0.1/")},
		{name: "对话：一轮要调 7 个工具", script: []scriptedRound{
			round(append(many, &llm.Chunk{Type: llm.ChunkDone, FinishReason: llm.FinishToolCalls, Usage: &llm.Usage{InputTokens: 10, OutputTokens: 5}, ProviderTurn: "提供商原样的一轮"})...), answer("都正常")}, run: asking("都看看")},
		{name: "对话：很长的工具结果", script: []scriptedRound{round(toolCall("l1", "long_text", `{}`), usageDone(llm.FinishToolCalls, 10, 5, 0)), answer("看完了")}, run: asking("读长的")},
		{name: "对话：工具轮次用完，再要一次结论", script: append(lookRounds(6), answer("web-1 正常")), run: asking("一直查")},
		{name: "对话：工具轮次用完后仍只要调工具", script: lookRounds(7), run: asking("一直查")},
		{name: "对话：带工具的一轮输出到了上限", script: append(lookRounds(1), round(text("写到一半"), toolCall("x1", "look_pod", `{"name":"we`), usageDone(llm.FinishLength, 500, 99, 0))), run: asking("查一下")},
		{name: "对话：被安全审核拦下", script: []scriptedRound{round(text("一部分"), usageDone(llm.FinishContentFilter, 50, 5, 0))}, run: asking("查一下")},
		{name: "对话：最后没写文字", script: append(lookRounds(1), round(usageDone(llm.FinishStop, 50, 1, 0))), run: asking("查一下")},
		{name: "对话：第二轮的流半截断了", script: append(lookRounds(1), round(text("半截"), &llm.Chunk{Type: llm.ChunkError, Error: llm.ErrStreamIncomplete, Usage: &llm.Usage{InputTokens: 70}})), run: asking("查一下")},
		{name: "对话：第一次调模型就被拒", script: []scriptedRound{{err: &llm.HTTPError{Provider: "openai", StatusCode: http.StatusUnauthorized}}}, run: asking("查一下")},
		{name: "对话：工具执行到一半用户停止，接着再问", script: []scriptedRound{waiting, answer("第二问的回答")}, run: func(t *testing.T, r *loopRig) {
			r.ask(t, "第一问", 5*time.Second)
			r.ask(t, "第二问", 0)
		}},
		{name: "对话：文字输出到一半用户停止，接着再问", script: append(lookRounds(1), slowText, answer("第二问的回答")), run: func(t *testing.T, r *loopRig) {
			r.ask(t, "第一问", 2500*time.Millisecond)
			r.ask(t, "第二问", 0)
		}},
		{name: "对话：整体超时，接着再问", script: []scriptedRound{
			round(toolCall("w1", "wait_agent", `{"seconds":100}`), usageDone(llm.FinishToolCalls, 100, 10, 0)),
			round(toolCall("w2", "wait_agent", `{"seconds":100}`), toolCall("w3", "wait_agent", `{"seconds":1}`), usageDone(llm.FinishToolCalls, 200, 10, 0)),
			answer("第二问的回答")}, run: func(t *testing.T, r *loopRig) {
			r.ask(t, "第一问", 0)
			r.ask(t, "第二问", 0)
		}},
		{name: "对话：窗口放不下之前的问答", window: 8192, setup: pastTurns(3, 5000), script: append(lookRounds(2), answer("好")), run: asking("现在怎么样")},
		{name: "对话：带工具调用的那一行没存进库，接着再问", script: append(lookRounds(1), answer("第一问的回答"), answer("第二问的回答")),
			setup: func(r *loopRig) { r.failSave = func(m *database.AIMessage) bool { return m.ToolCalls != "" } }, run: func(t *testing.T, r *loopRig) {
				r.ask(t, "第一问", 0)
				r.ask(t, "第二问", 0)
			}},
	}
}

// ==================== 调查 ====================

func analyzeCases() []loopCase {
	submit := func(id, params string) *llm.Chunk { return toolCall(id, "submit_report", params) }
	noFinish := func(maxRounds int) func(*testing.T, *loopRig) {
		return func(t *testing.T, r *loopRig) {
			r.analyze(t, maxRounds, 0, func(q *AnalyzeRequest) { q.Finish, q.ReportParts = nil, nil })
		}
	}
	return []loopCase{
		{name: "调查：第一轮没取证，提醒后取证、交报告", script: []scriptedRound{
			answer("我猜是内存"),
			round(text("去查"), toolCall("a1", "look_pod", `{"name":"web-1"}`), toolCall("a2", "look_pod", `{"name":"missing"}`), toolCall("a3", "read_secret", `{}`), usageDone(llm.FinishToolCalls, 1000, 50, 800)),
			round(text("交"), submit("s1", `{}`), usageDone(llm.FinishToolCalls, 1100, 60, 900))}, run: analyzing(8)},
		{name: "调查：取证与交报告同一轮、部分被退回、报告被退回一次", script: []scriptedRound{
			round(toolCall("a1", "look_pod", `{"name":"web-1"}`), submit("s1", `{}`), usageDone(llm.FinishToolCalls, 10, 5, 0)),
			round(toolCall("p1", "submit_part", `{"name":"bad"}`), submit("s2", `{}`), usageDone(llm.FinishToolCalls, 10, 5, 0)),
			round(toolCall("p2", "submit_part", `{}`), submit("s3", `{"name":"bad"}`), usageDone(llm.FinishToolCalls, 10, 5, 0)),
			round(submit("s4", `{}`), toolCall("a2", "look_pod", `{"name":"web-2"}`), usageDone(llm.FinishToolCalls, 10, 5, 0))}, run: analyzing(8)},
		{name: "调查：一直取证不交，到收尾也不交", script: lookRounds(5), run: analyzing(5)},
		{name: "调查：没有交报告的工具，某轮不调工具即结果", script: append(lookRounds(1), answer("结论")), run: noFinish(4)},
		{name: "调查：没有交报告的工具，轮次用完", script: lookRounds(3), run: noFinish(3)},
		{name: "调查：交报告的那一轮输出到了上限", script: append(lookRounds(1), round(submit("s1", `{}`), usageDone(llm.FinishLength, 500, 99, 0))), run: analyzing(6)},
		{name: "调查：第二轮的流半截断了", script: append(lookRounds(1), round(text("半截"), &llm.Chunk{Type: llm.ChunkError, Error: llm.ErrStreamIncomplete, Usage: &llm.Usage{InputTokens: 70}})), run: analyzing(6)},
		{name: "调查：第一次调模型就被拒", script: []scriptedRound{{err: &llm.HTTPError{Provider: "openai", StatusCode: http.StatusUnauthorized}}}, run: analyzing(6)},
		{name: "调查：工具执行到一半被取消", script: []scriptedRound{
			round(toolCall("w1", "wait_agent", `{"seconds":30}`), toolCall("w2", "look_pod", `{"name":"web-1"}`), usageDone(llm.FinishToolCalls, 100, 10, 0))}, run: func(t *testing.T, r *loopRig) { r.analyze(t, 6, 5*time.Second, nil) }},
		{name: "调查：整体超时", script: []scriptedRound{
			round(toolCall("w1", "wait_agent", `{"seconds":200}`), usageDone(llm.FinishToolCalls, 100, 10, 0)),
			round(toolCall("w2", "wait_agent", `{"seconds":200}`), usageDone(llm.FinishToolCalls, 100, 10, 0))}, run: analyzing(6)},
		{name: "调查：第一轮就放不进窗口", window: 2000, run: func(t *testing.T, r *loopRig) {
			r.analyze(t, 6, 0, func(q *AnalyzeRequest) { q.UserPrompt = strings.Repeat("证", 5000) })
		}},
		{name: "调查：查了一轮之后放不进窗口", window: 40000, script: []scriptedRound{
			round(toolCall("l1", "long_text", `{}`), toolCall("l2", "long_text", `{}`), toolCall("l3", "long_text", `{}`), usageDone(llm.FinishToolCalls, 100, 10, 0))}, run: analyzing(6)},
		{name: "摘要：答完", script: []scriptedRound{answer("一段摘要")}, run: completing},
		{name: "摘要：流半截断了", script: []scriptedRound{round(text("半截"), &llm.Chunk{Type: llm.ChunkError, Error: llm.ErrStreamIncomplete, Usage: &llm.Usage{InputTokens: 70}})}, run: completing},
		{name: "摘要：调模型就被拒", script: []scriptedRound{{err: &llm.HTTPError{Provider: "openai", StatusCode: http.StatusUnauthorized}}}, run: completing},
	}
}

func completing(t *testing.T, r *loopRig) {
	res, err := r.service(t).Complete(context.Background(), &CompleteRequest{SystemPrompt: "摘要的系统提示词", UserPrompt: "事件"})
	if err != nil {
		r.result = append(r.result, fmt.Sprintf("出错 %s：%v", ErrorCode(err), err))
		return
	}
	res.Duration = 0
	r.result = append(r.result, "结果 "+asLine(res))
}
