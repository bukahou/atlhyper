package ai

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/store/database"
)

// loopRig 跑一次提问或调查，记下四样东西：发给模型的、流给页面的、存进库的、记的账（时钟用 synctest 的假时钟）
type loopRig struct {
	mu     sync.Mutex
	script []scriptedRound
	played int // 脚本走到第几轮
	asked  int // 收到过几次请求（含发之前就被打断的）
	window int // 模型的上下文窗口；0 = 未知
	// failSave 存这一行时库出错；nil = 都存得进
	failSave func(m *database.AIMessage) bool

	history   []*database.AIMessage // 库里的消息
	preloaded int                   // 其中开始之前就有的条数
	previous  []string              // 上一次请求的各条消息
	header    string                // 上一次请求的系统提示词、工具清单、工具要求

	requests []*llm.Request // 每次请求原样留一份（消息另拷，之后的几轮不影响它）

	toModel, toPage, bills, statuses, result []string
}

// scriptedRound 假模型的一轮：依次发出 chunks；⛔ 不看请求的内容
type scriptedRound struct {
	chunks []*llm.Chunk
	pace   time.Duration // 每段之前隔多久
	err    error         // 不为 nil：调模型就失败
	// known 这一轮被打断时已知的用量（像 Claude 那样开头就给出输入用量）
	known *llm.Usage
}

func round(chunks ...*llm.Chunk) scriptedRound { return scriptedRound{chunks: chunks} }

func toolCall(id, name, params string) *llm.Chunk { return callWith(id, name, params) }

func usageDone(reason llm.FinishReason, in, out, cacheRead int) *llm.Chunk {
	return &llm.Chunk{Type: llm.ChunkDone, FinishReason: reason, Usage: &llm.Usage{InputTokens: in, OutputTokens: out, CacheReadInputTokens: cacheRead}}
}

// ==================== 假模型 ====================

func (r *loopRig) ChatStream(ctx context.Context, req *llm.Request) (<-chan *llm.Chunk, error) {
	r.recordRequest(ctx, req)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.mu.Lock()
	i := r.played
	r.played++
	r.mu.Unlock()
	if i >= len(r.script) {
		return nil, errors.New("脚本里没有这一轮")
	}
	step := r.script[i]
	if step.err != nil {
		return nil, step.err
	}
	ch := make(chan *llm.Chunk, 32)
	go func() {
		defer close(ch)
		interrupted := func() { ch <- &llm.Chunk{Type: llm.ChunkError, Error: ctx.Err(), Usage: step.known} }
		for _, c := range step.chunks {
			if step.pace > 0 {
				select {
				case <-time.After(step.pace):
				case <-ctx.Done():
					interrupted()
					return
				}
			}
			ch <- c
		}
	}()
	return ch, nil
}

func (r *loopRig) Close() error { return nil }

// wireMessage 一条消息里会发给模型的部分（失败类别不发给模型，不在这里）
type wireMessage struct {
	Role       string         `json:"role"`
	Content    string         `json:"content,omitempty"`
	ToolCalls  []llm.ToolCall `json:"toolCalls,omitempty"`
	ResultOf   string         `json:"resultOf,omitempty"`
	ResultTool string         `json:"resultTool,omitempty"`
	Result     string         `json:"result,omitempty"`
	IsError    bool           `json:"isError,omitempty"`
	Turn       any            `json:"providerTurn,omitempty"`
}

func (r *loopRig) recordRequest(ctx context.Context, req *llm.Request) {
	tools, _ := json.Marshal(req.Tools)
	header := fmt.Sprintf("系统提示词 %s，工具 %d 个 %s，工具要求 %q %s", digest(req.SystemPrompt), len(req.Tools), digest(string(tools)), req.ToolChoice.Mode, req.ToolChoice.Name)
	lines := make([]string, len(req.Messages))
	for i, m := range req.Messages {
		w := wireMessage{Role: m.Role, Content: maskNumbers(m.Content), ToolCalls: m.ToolCalls, Turn: m.ProviderTurn}
		if m.ToolResult != nil {
			w.ResultOf, w.ResultTool, w.Result, w.IsError = m.ToolResult.CallID, m.ToolResult.Name, maskNumbers(m.ToolResult.Content), m.ToolResult.IsError
		}
		lines[i] = asLine(w)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := *req
	cp.Messages = append([]llm.Message(nil), req.Messages...)
	r.requests = append(r.requests, &cp)
	r.asked++
	title := fmt.Sprintf("第 %d 次", r.asked)
	if ctx.Err() != nil {
		title += "（发之前已被打断）"
	}
	if header == r.header {
		header = "系统提示词、工具、工具要求同上一次"
	} else {
		r.header = header
	}
	same := 0
	for same < len(lines) && same < len(r.previous) && lines[same] == r.previous[same] {
		same++
	}
	r.toModel = append(r.toModel, title+"："+header)
	if same > 0 {
		r.toModel = append(r.toModel, fmt.Sprintf("  前 %d 条与上一次逐字相同（上一次共 %d 条）", same, len(r.previous)))
	}
	for _, l := range lines[same:] {
		r.toModel = append(r.toModel, "  "+l)
	}
	r.previous = lines
}

var boundaryNumber = regexp.MustCompile(`(编号=\\*")[0-9a-f]{12}`)

// maskNumbers 界线的编号每个进程不同，记下来之前换成固定的写法（也认 JSON 转义过的）
func maskNumbers(s string) string { return boundaryNumber.ReplaceAllString(s, "${1}000000000000") }

// digest 长度与摘要：逐字节相同才相同
func digest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return fmt.Sprintf("%d 字节 %s", len(s), hex.EncodeToString(sum[:6]))
}

// asLine 一个值写成一行 JSON；太长的留开头，其余用摘要代表
func asLine(v any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return err.Error()
	}
	s := strings.TrimSpace(buf.String())
	if r := []rune(s); len(r) > 700 {
		return string(r[:300]) + " …（全长 " + digest(s) + "）"
	}
	return s
}

// ==================== 跑一次、写成文字 ====================

// ask 提问一次；stopAfter > 0 时过这么久用户点停止
func (r *loopRig) ask(t *testing.T, question string, stopAfter time.Duration) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if stopAfter > 0 {
		time.AfterFunc(stopAfter, cancel)
	}
	ch, err := r.service(t).Chat(ctx, &ChatRequest{ConversationID: 7, ClusterID: "c1", UserID: 7, Username: "alice", Level: 1, Message: question,
		Language: "zh", TimeZone: time.FixedZone("UTC+9", 9*3600), Allow: allowEverything})
	if err != nil {
		t.Fatal(err)
	}
	for c := range ch {
		line := asLine(c)
		if c.Type == "done" {
			r.mu.Lock()
			line += fmt.Sprintf("（这时已记账 %d 笔）", len(r.bills))
			r.mu.Unlock()
		}
		r.toPage = append(r.toPage, line)
	}
}

// analyze 调查一次；with 改请求（如去掉交报告的工具）
func (r *loopRig) analyze(t *testing.T, maxRounds int, stopAfter time.Duration, with func(*AnalyzeRequest)) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if stopAfter > 0 {
		time.AfterFunc(stopAfter, cancel)
	}
	submit := func(name string) *toolkit.Tool {
		return toolkit.MustDefine(toolkit.Spec[rigParams]{Name: name, Description: "交", Permission: toolkit.PermNone, Sensitivity: toolkit.S0Shape,
			Handler: func(_ context.Context, _ string, p rigParams) (string, error) {
				if p.Name == "bad" {
					return "", &toolkit.ParamIssuesError{Issues: []toolkit.ParamIssue{{Field: "name", Category: toolkit.IssueSchema, Section: "name", Detail: "不合格"}}}
				}
				return "收到", nil
			}})
	}
	req := &AnalyzeRequest{ClusterID: "c1", Role: RoleAnalysis, IncidentID: "inc-1", SystemPrompt: "调查的系统提示词", UserPrompt: "事件的证据", MaxRounds: maxRounds,
		Allow: allowEverything, Channel: toolbase.ChannelAnalysis, Actor: toolbase.SystemActor(2), Via: toolbase.ViaIncident("inc-1"),
		TimeZone: time.FixedZone("UTC+9", 9*3600), Finish: submit("submit_report"), ReportParts: []*toolkit.Tool{submit("submit_part")},
		OnStep: func(s AnalyzeStep) { r.result = append(r.result, "一轮做完 "+asLine(s)) }}
	if with != nil {
		with(req)
	}
	res, err := r.service(t).Analyze(ctx, req)
	if err != nil {
		r.result = append(r.result, fmt.Sprintf("出错 %s：%v", ErrorCode(err), err))
		return
	}
	steps := res.Steps
	res.Steps, res.Duration = nil, 0
	r.result = append(r.result, fmt.Sprintf("结果 %s，步骤 %d 轮", asLine(res), len(steps)))
}

// savedRow 库里的一行（空的列不写）
type savedRow struct {
	ID                int64 `json:",omitempty"`
	ConversationID    int64 `json:"-"`
	Role              string
	Content           string    `json:",omitempty"`
	ToolCalls         string    `json:",omitempty"`
	Refs              string    `json:",omitempty"`
	ViewPermission    string    `json:",omitempty"`
	Sensitivity       string    `json:",omitempty"`
	AccessLabel       string    `json:",omitempty"`
	WithheldReason    string    `json:",omitempty"`
	Redactions        string    `json:",omitempty"`
	Narrowed          string    `json:",omitempty"`
	EndReason         string    `json:",omitempty"`
	HistoryIncomplete bool      `json:",omitempty"`
	CreatedAt         time.Time `json:"-"`
}

// text 这一次的全部记录
func (r *loopRig) text() string {
	var b strings.Builder
	section := func(title string, lines []string) {
		if len(lines) == 0 {
			return
		}
		b.WriteString("-- " + title + "\n")
		for _, l := range lines {
			b.WriteString(l + "\n")
		}
	}
	var saved []string
	for _, m := range r.history[r.preloaded:] {
		saved = append(saved, asLine(savedRow(*m)))
	}
	section("发给模型", r.toModel)
	section("流给页面", r.toPage)
	section("存进库", saved)
	section("步骤与结果", r.result)
	section("记账", r.bills)
	section("提供商状态", r.statuses)
	return b.String()
}
