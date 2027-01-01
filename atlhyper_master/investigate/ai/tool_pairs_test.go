package ai

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/store/database"
)

// wireStep 请求体里按先后的一段：文字、工具调用或工具结果。ID 是这家用来配对的东西：有调用 ID 的是 ID，没有的（Gemini、Ollama）是工具名
type wireStep struct {
	Turn int // 第几条消息
	Role string
	Kind string // text / call / result
	ID   string
}

// pairingProblems 五家共同的规矩：一条助手消息里的每个调用，紧接着就要有它的结果（中间不能有别的），结果都要找得到调用；
// 用 ID 配对的，ID 不能重复
func pairingProblems(steps []wireStep, uniqueIDs bool) []string {
	var problems, open []string
	used := map[string]bool{}
	for i, s := range steps {
		switch s.Kind {
		case "call":
			if len(open) > 0 && i > 0 && steps[i-1].Turn != s.Turn {
				problems = append(problems, fmt.Sprintf("第 %d 条又调工具时 %v 还没有结果", s.Turn+1, open))
				open = nil
			}
			if uniqueIDs && used[s.ID] {
				problems = append(problems, "调用 ID 重复："+s.ID)
			}
			used[s.ID] = true
			open = append(open, s.ID)
		case "result":
			n := slices.Index(open, s.ID)
			if n < 0 {
				problems = append(problems, fmt.Sprintf("第 %d 条的结果找不到调用：%s", s.Turn+1, s.ID))
				continue
			}
			open = slices.Delete(open, n, n+1)
		default:
			if len(open) > 0 && steps[i-1].Turn != s.Turn {
				problems = append(problems, fmt.Sprintf("第 %d 条之前 %v 没有结果", s.Turn+1, open))
				open = nil
			}
		}
	}
	if len(open) > 0 {
		problems = append(problems, fmt.Sprintf("最后 %v 没有结果", open))
	}
	return problems
}

type anyMap = map[string]any

func listOf(v any) []anyMap {
	items, _ := v.([]any)
	out := make([]anyMap, 0, len(items))
	for _, it := range items {
		if m, ok := it.(anyMap); ok {
			out = append(out, m)
		}
	}
	return out
}

func str(v any) string { s, _ := v.(string); return s }

// wireReaders 各家请求体 → 按先后的各段
var wireReaders = map[string]func(body anyMap) []wireStep{
	"anthropic": func(body anyMap) (steps []wireStep) {
		for i, m := range listOf(body["messages"]) {
			for _, b := range listOf(m["content"]) {
				s := wireStep{Turn: i, Role: str(m["role"]), Kind: "text"}
				switch str(b["type"]) {
				case "tool_use":
					s.Kind, s.ID = "call", str(b["id"])
				case "tool_result":
					s.Kind, s.ID = "result", str(b["tool_use_id"])
				}
				steps = append(steps, s)
			}
		}
		return steps
	},
	"openai": func(body anyMap) (steps []wireStep) {
		for i, m := range listOf(body["messages"]) {
			role := str(m["role"])
			if role == "tool" {
				steps = append(steps, wireStep{Turn: i, Role: role, Kind: "result", ID: str(m["tool_call_id"])})
				continue
			}
			if m["content"] != nil {
				steps = append(steps, wireStep{Turn: i, Role: role, Kind: "text"})
			}
			for _, c := range listOf(m["tool_calls"]) {
				steps = append(steps, wireStep{Turn: i, Role: role, Kind: "call", ID: str(c["id"])})
			}
		}
		return steps
	},
	"gemini": func(body anyMap) (steps []wireStep) {
		for i, m := range listOf(body["contents"]) {
			for _, p := range listOf(m["parts"]) {
				s := wireStep{Turn: i, Role: str(m["role"]), Kind: "text"}
				if c, ok := p["functionCall"].(anyMap); ok {
					s.Kind, s.ID = "call", str(c["name"])
				}
				if r, ok := p["functionResponse"].(anyMap); ok {
					s.Kind, s.ID = "result", str(r["name"])
				}
				steps = append(steps, s)
			}
		}
		return steps
	},
	// Ollama 的结果不带是哪个调用的：按先后配
	"ollama": func(body anyMap) (steps []wireStep) {
		n := 0
		for i, m := range listOf(body["messages"]) {
			role := str(m["role"])
			if role == "tool" {
				steps = append(steps, wireStep{Turn: i, Role: role, Kind: "result", ID: fmt.Sprint(n)})
				n++
				continue
			}
			if str(m["content"]) != "" {
				steps = append(steps, wireStep{Turn: i, Role: role, Kind: "text"})
			}
			n = 0
			for k := range listOf(m["tool_calls"]) {
				steps = append(steps, wireStep{Turn: i, Role: role, Kind: "call", ID: fmt.Sprint(k)})
			}
		}
		return steps
	},
	"bedrock": func(body anyMap) (steps []wireStep) {
		for i, m := range listOf(body["messages"]) {
			for _, b := range listOf(m["content"]) {
				s := wireStep{Turn: i, Role: str(m["role"]), Kind: "text"}
				if c, ok := b["toolUse"].(anyMap); ok {
					s.Kind, s.ID = "call", str(c["toolUseId"])
				}
				if r, ok := b["toolResult"].(anyMap); ok {
					s.Kind, s.ID = "result", str(r["toolUseId"])
				}
				steps = append(steps, s)
			}
		}
		return steps
	},
}

// checkEveryWire 用五家真的适配层把 req 换成请求体，返回每家不合配对规矩的地方
func checkEveryWire(t *testing.T, req *llm.Request) map[string][]string {
	t.Helper()
	var bodies []string
	record := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
		http.Error(w, `{}`, http.StatusBadRequest)
	})
	plain, secure := httptest.NewServer(record), httptest.NewTLSServer(record)
	defer plain.Close()
	defer secure.Close()
	clients := wireClients(t, plain)
	clients["bedrock"] = bedrockWireClient(t, secure)
	out := map[string][]string{}
	for name, read := range wireReaders {
		var body anyMap
		if err := json.Unmarshal([]byte(sentBody(t, clients[name], &bodies, req)), &body); err != nil {
			t.Fatal(err)
		}
		steps := read(body)
		if !slices.ContainsFunc(steps, func(s wireStep) bool { return s.Kind == "call" }) {
			out[name] = append(out[name], "请求体里没有工具调用：这个用例什么也没核对到")
		}
		out[name] = append(out[name], pairingProblems(steps, name != "gemini" && name != "ollama")...)
	}
	return out
}

// 提问中途停下、半截断掉、没存全之后接着再问：五家的请求里工具调用与结果都成对（不成对时接口拒收，这个对话就再也问不下去）
func TestChat_NextQuestionPairedForEveryProvider(t *testing.T) {
	waiting := round(text("问一下 Agent"), toolCall("w1", "wait_agent", `{"seconds":30}`), toolCall("w2", "look_pod", `{"name":"web-1"}`), usageDone(llm.FinishToolCalls, 100, 10, 0))
	broken := round(text("半截"), &llm.Chunk{Type: llm.ChunkError, Error: llm.ErrStreamIncomplete})
	twoTurns := func(stopAfter time.Duration) func(*testing.T, *loopRig) {
		return func(t *testing.T, r *loopRig) {
			r.ask(t, "第一问", stopAfter)
			r.ask(t, "第二问", 0)
		}
	}
	oldRow := func(m database.AIMessage) *database.AIMessage {
		m.ConversationID, m.CreatedAt = 7, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
		return &m
	}
	cases := []loopCase{
		{name: "工具执行到一半用户停止", script: []scriptedRound{waiting, answer("好")}, run: twoTurns(5 * time.Second)},
		{name: "工具执行到一半整体超时", script: []scriptedRound{
			round(toolCall("w1", "wait_agent", `{"seconds":600}`), toolCall("w2", "look_pod", `{"name":"web-1"}`), usageDone(llm.FinishToolCalls, 1, 1, 0)), answer("好")}, run: twoTurns(0)},
		{name: "查了一轮之后流半截断了", script: append(lookRounds(1), broken, answer("好")), run: twoTurns(0)},
		{name: "一轮要调 7 个工具，之后断了", script: []scriptedRound{
			round(text("都看"), toolCall("m1", "look_pod", `{}`), toolCall("m2", "look_pod", `{}`), toolCall("m3", "look_pod", `{}`), toolCall("m4", "look_pod", `{}`), toolCall("m5", "look_pod", `{}`), toolCall("m6", "look_pod", `{}`), toolCall("m7", "look_pod", `{}`), usageDone(llm.FinishToolCalls, 1, 1, 0)),
			broken, answer("好")}, run: twoTurns(0)},
		{name: "工具结果没存进库", script: append(lookRounds(2), answer("好"), answer("好")), run: twoTurns(0),
			setup: func(r *loopRig) { r.failSave = func(m *database.AIMessage) bool { return m.Role == "tool" } }},
		{name: "带调用的那一行有一轮没存进库", script: append(lookRounds(2), answer("好"), answer("好")), run: twoTurns(0),
			setup: func(r *loopRig) {
				r.failSave = func(m *database.AIMessage) bool { return m.ToolCalls != "" && m.Content == "第 1 轮" }
			}},
		{name: "第一问的提问没存进库", script: append(lookRounds(1), answer("好"), waiting, answer("好")), run: twoTurns(0),
			setup: func(r *loopRig) {
				r.failSave = func(m *database.AIMessage) bool { return m.Role == "user" && m.Content == "第一问" }
			}},
		{name: "库里已有的：进程在工具执行中重启，留下没有结果的调用", script: []scriptedRound{answer("好")}, run: asking("接着问"), setup: func(r *loopRig) {
			r.history = append(r.history, oldRow(database.AIMessage{Role: "user", Content: "问"}),
				oldRow(database.AIMessage{Role: "assistant", ToolCalls: `[{"id":"o1","name":"look_pod","params":"{}"},{"id":"o2","name":"look_pod","params":"{}"}]`}),
				oldRow(database.AIMessage{Role: "tool", Content: `{"callId":"o1","name":"look_pod","content":"ok"}`, Sensitivity: "S0"}))
		}},
		{name: "库里已有的：调用的参数不是合法 JSON（另一家的模型写坏的）", script: []scriptedRound{answer("好")}, run: asking("接着问"), setup: func(r *loopRig) {
			r.history = append(r.history, oldRow(database.AIMessage{Role: "user", Content: "问"}),
				oldRow(database.AIMessage{Role: "assistant", ToolCalls: `[{"id":"o1","name":"look_pod","params":"{\"name\":"}]`}),
				oldRow(database.AIMessage{Role: "tool", Content: `{"callId":"o1","name":"look_pod","content":"参数不合法","isError":true}`, Sensitivity: "S0"}))
		}},
		{name: "库里已有的：各轮用同一个调用 ID（不给 ID 的厂商留下的）", script: []scriptedRound{answer("好")}, run: asking("接着问"), setup: func(r *loopRig) {
			r.history = append(r.history, oldRow(database.AIMessage{Role: "user", Content: "问"}))
			for range 2 {
				r.history = append(r.history, oldRow(database.AIMessage{Role: "assistant", ToolCalls: `[{"id":"call_look_pod","name":"look_pod","params":"{}"},{"id":"call_look_pod","name":"look_pod","params":"{}"}]`}),
					oldRow(database.AIMessage{Role: "tool", Content: `{"callId":"call_look_pod","name":"look_pod","content":"1"}`, Sensitivity: "S0"}),
					oldRow(database.AIMessage{Role: "tool", Content: `{"callId":"call_look_pod","name":"look_pod","content":"2"}`, Sensitivity: "S0"}))
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := &loopRig{script: c.script}
			synctest.Test(t, func(t *testing.T) {
				if c.setup != nil {
					c.setup(r)
				}
				c.run(t, r)
			})
			for name, problems := range checkEveryWire(t, r.requests[len(r.requests)-1]) {
				for _, p := range problems {
					t.Errorf("%s：%s", name, p)
				}
			}
		})
	}
}

// 核对本身有效：不成对的历史、重复的 ID 各家都说得出问题
func TestPairingProblems_SeesBrokenHistory(t *testing.T) {
	call := llm.Message{Role: "assistant", Content: "查", ToolCalls: []llm.ToolCall{{ID: "a", Name: "t1", Params: "{}"}, {ID: "b", Name: "t2", Params: "{}"}}}
	result := func(id, name string) llm.Message {
		return llm.Message{Role: "tool", ToolResult: &llm.ToolResult{CallID: id, Name: name, Content: "ok"}}
	}
	user := llm.Message{Role: "user", Content: "问"}
	for name, problems := range checkEveryWire(t, &llm.Request{Messages: []llm.Message{user, call, result("a", "t1"), user}}) {
		if len(problems) == 0 {
			t.Errorf("%s：少一个结果没看出来", name)
		}
	}
	for name, problems := range checkEveryWire(t, &llm.Request{Messages: []llm.Message{user, call, result("a", "t1"), result("b", "t2"), user}}) {
		if len(problems) != 0 {
			t.Errorf("%s：成对的历史说有问题：%v", name, problems)
		}
	}
	steps := []wireStep{{Kind: "call", ID: "x"}, {Turn: 1, Kind: "result", ID: "x"}, {Turn: 2, Kind: "call", ID: "x"}, {Turn: 3, Kind: "result", ID: "x"}}
	if len(pairingProblems(steps, true)) != 1 || len(pairingProblems(steps, false)) != 0 {
		t.Error("重复的 ID 只对用 ID 配对的算问题")
	}
}

// 停下之后不再执行工具、不再问模型；库里每个调用都有结果，还没轮到的写明没有执行
func TestChat_StopLeavesPairedHistory(t *testing.T) {
	r := &loopRig{script: []scriptedRound{
		round(toolCall("w1", "wait_agent", `{"seconds":30}`), toolCall("w2", "look_pod", `{"name":"web-1"}`), usageDone(llm.FinishToolCalls, 100, 10, 0))}}
	synctest.Test(t, func(t *testing.T) { r.ask(t, "第一问", 5*time.Second) })
	if len(r.requests) != 1 {
		t.Errorf("停下之后又问了模型：共 %d 次", len(r.requests))
	}
	results := map[string]*llm.ToolResult{}
	for _, m := range r.history {
		if m.Role == "tool" {
			tr := decodeStoredMessage(m).ToolResult
			results[tr.CallID] = tr
		}
	}
	if w1 := results["w1"]; w1 == nil || !w1.IsError || w1.ErrorKind != string(llm.ErrKindCanceled) {
		t.Errorf("正在执行的那一个：%+v", w1)
	}
	if w2 := results["w2"]; w2 == nil || !w2.IsError || w2.Content != errStoppedBefore.Error() || w2.ErrorKind != string(llm.ErrKindCanceled) {
		t.Errorf("还没轮到的那一个应写明没有执行：%+v", w2)
	}
}

// 调查被取消之后同样不再执行工具、不再问模型
func TestAnalyze_StopRunsNothingMore(t *testing.T) {
	r := &loopRig{script: []scriptedRound{
		round(toolCall("w1", "wait_agent", `{"seconds":30}`), toolCall("w2", "look_pod", `{"name":"web-1"}`), usageDone(llm.FinishToolCalls, 100, 10, 0))}}
	var steps []AnalyzeStep
	synctest.Test(t, func(t *testing.T) {
		r.analyze(t, 6, 5*time.Second, func(q *AnalyzeRequest) { q.OnStep = func(s AnalyzeStep) { steps = append(steps, s) } })
	})
	if len(r.requests) != 1 {
		t.Errorf("取消之后又问了模型：共 %d 次", len(r.requests))
	}
	if len(steps) != 1 || len(steps[0].ToolCalls) != 2 || steps[0].ToolCalls[1].ResultSummary != errStoppedBefore.Error() {
		t.Errorf("还没轮到的那一步应写明没有执行：%+v", steps)
	}
}
