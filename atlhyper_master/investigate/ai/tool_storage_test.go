package ai

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/store/database"
)

// secretText 凭据档工具「读到」的原文（测试里一眼即假的占位）
const secretText = "DB_PASSWORD=<REDACTED>-placeholder"

// secretReads 凭据档的处理函数被执行了几次（应当一直是 0：四个通道都拦下）
var secretReads int

// leveledTools 一个按动作分三档的读工具（同 query_cluster 的形状）
func leveledTools() *toolkit.Registry {
	type params struct {
		Action string `json:"action" jsonschema:"动作"`
	}
	reg := toolkit.NewRegistry()
	reg.Register(toolkit.MustDefine(toolkit.Spec[params]{
		Name: "query_cluster", Description: "测试", Permission: toolkit.PermWorkloadEnvRead,
		Cases: []toolkit.AccessCase{
			{When: map[string]string{"action": "get_logs"}, Access: toolkit.Access{Permission: toolkit.PermPodLogsRead, Sensitivity: toolkit.S2Credential}, Label: toolkit.LabelContainerLogs,
				Instead: "要看退出原因用 list。"},
			{When: map[string]string{"action": "get"}, Access: toolkit.Access{Permission: toolkit.PermWorkloadEnvRead, Sensitivity: toolkit.S1Content}, Label: toolkit.LabelWorkloadObject},
			{When: map[string]string{"action": "list"}, Access: toolkit.Access{Permission: toolkit.PermWorkloadEnvRead, Sensitivity: toolkit.S0Shape}},
		},
		Refine: func(s *jsonschema.Schema) { s.Properties["action"].Enum = []any{"get_logs", "get", "list"} },
		ViewAt: func(_ params, c toolkit.AccessCase) *toolkit.ViewTarget {
			if c.Label == toolkit.LabelContainerLogs {
				return &toolkit.ViewTarget{Kind: "pod", Namespace: "shop", Name: "web-1"}
			}
			return nil
		},
		Handler: func(_ context.Context, _ string, p params) (string, error) {
			switch p.Action {
			case "get_logs":
				secretReads++
				return secretText, nil
			case "get":
				return "env: LOG_LEVEL=debug", nil
			}
			return "web-1 Running", nil
		},
	}))
	return reg
}

func callWith(id, name, params string) *llm.Chunk {
	return &llm.Chunk{Type: llm.ChunkToolCall, ToolCall: &llm.ToolCall{ID: id, Name: name, Params: params}}
}

func runChatWith(t *testing.T, s *aiServiceImpl, caller toolbase.Caller, history []llm.Message) []*ChatChunk {
	t.Helper()
	out := make(chan *ChatChunk, 64)
	s.chatLoop(context.Background(), "c1", 7, caller, history, out, true)
	close(out)
	var chunks []*ChatChunk
	for c := range out {
		chunks = append(chunks, c)
	}
	return chunks
}

// 凭据档不交给 AI：工具没执行，模型拿到的是「不交给 AI」与替代办法，流里这一步带原因、类别与「到资源页查看」的对象；
// 库里只存占位（原因 ceiling，与旧的「不保存」分得开）。阳性对照：同一轮的内容档照常执行、原文交给了模型
func TestS2NeverPersisted(t *testing.T) {
	secretReads = 0
	model := &scriptedLLM{rounds: [][]*llm.Chunk{
		{callWith("c1", "query_cluster", `{"action":"get_logs"}`), callWith("c2", "query_cluster", `{"action":"get"}`), done(1, 1)},
		{text("看完了"), done(1, 1)},
	}}
	reg := leveledTools()
	msgs := &memMsgRepo{}
	s := &aiServiceImpl{providerRepo: &usageProviderRepo{}, msgRepo: msgs, convRepo: memConvRepo{}, tools: reg, base: testBase(t, reg),
		newClient: func(llm.Config) (llm.LLMClient, error) { return model, nil }}
	chunks := runChatWith(t, s, testCaller(), []llm.Message{{Role: "user", Content: "看看 web-1"}})

	if len(model.requests) != 2 {
		t.Fatalf("问了模型 %d 次", len(model.requests))
	}
	if secretReads != 0 {
		t.Errorf("凭据档的处理函数执行了 %d 次", secretReads)
	}
	sawContent, sawWithheld := false, false
	for _, m := range model.requests[1].Messages {
		if m.ToolResult == nil {
			continue
		}
		if strings.Contains(m.ToolResult.Content, secretText) {
			t.Errorf("模型那一侧收到了凭据档的原文：%q", m.ToolResult.Content)
		}
		if strings.Contains(m.ToolResult.Content, "LOG_LEVEL") {
			sawContent = true
		}
		if m.ToolResult.CallID == "c1" && strings.Contains(m.ToolResult.Content, "不交给 AI：容器日志。要看退出原因用 list。") && m.ToolResult.IsError {
			sawWithheld = true
		}
	}
	if !sawContent {
		t.Fatal("阳性对照失败：同一轮的内容档没交给模型（工具没执行？）")
	}
	if !sawWithheld {
		t.Error("模型要拿到「不交给 AI」与替代办法")
	}
	var live *ChatChunk
	for _, c := range chunks {
		if c.Type == "tool_result" && c.CallID == "c1" {
			live = c
		}
	}
	if live == nil || live.Withheld == nil || live.Withheld.Reason != toolbase.WithheldCeiling || live.Withheld.Label != toolkit.LabelContainerLogs ||
		live.Withheld.ViewAt == nil || live.Withheld.ViewAt.Kind != "pod" || live.Withheld.ViewAt.Name != "web-1" {
		t.Errorf("流里的这一步：%+v", live)
	}

	var s2, s1 *database.AIMessage
	for _, m := range msgs.saved {
		if strings.Contains(m.Content, secretText) || strings.Contains(m.ToolCalls, secretText) || strings.Contains(m.Refs, secretText) {
			t.Errorf("库里出现了凭据档的原文：%+v", m)
		}
		if m.Role == "tool" && strings.Contains(m.Content, `"c1"`) {
			s2 = m
		}
		if m.Role == "tool" && strings.Contains(m.Content, `"c2"`) {
			s1 = m
		}
	}
	if s2 == nil || s2.Sensitivity != "S2" || s2.ViewPermission != toolkit.PermPodLogsRead || s2.AccessLabel != toolkit.LabelContainerLogs || s2.WithheldReason != "ceiling" {
		t.Errorf("凭据档的行：%+v", s2)
	}
	if s1 == nil || s1.Sensitivity != "S1" || s1.WithheldReason != "" || !strings.Contains(s1.Content, "LOG_LEVEL") {
		t.Errorf("内容档照存：%+v", s1)
	}

	// 页面读回：不交给 AI 的占位，带「到资源页查看」的对象
	got := testToMessage(s2)
	if got.ToolResult == nil || got.ToolResult.Content != "" || got.ToolResult.Withheld == nil || got.ToolResult.Withheld.Reason != toolbase.WithheldCeiling ||
		got.ToolResult.Withheld.Label != toolkit.LabelContainerLogs || got.ToolResult.CallID != "c1" {
		t.Errorf("读回：%+v", got.ToolResult)
	}
	b, _ := json.Marshal(got)
	if !strings.Contains(string(b), `"withheld":{"reason":"ceiling","label":"container_logs","viewAt":{"kind":"pod","namespace":"shop","name":"web-1"}}`) {
		t.Errorf("接口 JSON：%s", b)
	}
	// 续聊回放：调用编号不变，内容是一句「不交给 AI」
	replayed := s.replayMessages(context.Background(), []*database.AIMessage{s2}, allowEverything, time.Now())
	if tr := replayed[0].ToolResult; tr == nil || tr.CallID != "c1" || tr.Content != "这部分内容不交给 AI：容器日志（这一步没有执行）" {
		t.Errorf("回放：%+v", replayed[0].ToolResult)
	}
	// 旧的「不保存」占位照旧读回 sensitivity（⛔ 不改说成不交给 AI）
	old := *s2
	old.WithheldReason = "sensitivity"
	if w := testToMessage(&old).ToolResult.Withheld; w == nil || w.Reason != toolbase.WithheldSensitivity {
		t.Errorf("旧占位：%+v", w)
	}
}

// 降级后续聊：发给模型的历史里没有旧的内容档原文（换成一句原因），工具调用与结果仍成对、调用编号不变、不算失败
func TestReplayUsesView(t *testing.T) {
	reg := leveledTools()
	// 第一次：有权限的人问，内容档与形状档各一步
	first := &scriptedLLM{rounds: [][]*llm.Chunk{
		{callWith("c1", "query_cluster", `{"action":"get"}`), callWith("c2", "query_cluster", `{"action":"list"}`), done(1, 1)},
		{text("看完了"), done(1, 1)},
	}}
	msgs := &memMsgRepo{}
	s := &aiServiceImpl{providerRepo: &usageProviderRepo{}, msgRepo: msgs, convRepo: memConvRepo{}, tools: reg, base: testBase(t, reg),
		newClient: func(llm.Config) (llm.LLMClient, error) { return first, nil }}
	runChatWith(t, s, testCaller(), []llm.Message{{Role: "user", Content: "看看 web-1"}})

	// 降级：没有 workload.env.read 了
	downgraded := func(p string) bool { return p != toolkit.PermWorkloadEnvRead }
	history := s.replayMessages(context.Background(), msgs.saved, downgraded, time.Now())
	var calls, results []string
	for _, m := range history {
		for _, tc := range m.ToolCalls {
			calls = append(calls, tc.ID)
		}
		if m.ToolResult == nil {
			continue
		}
		results = append(results, m.ToolResult.CallID)
		if m.ToolResult.IsError {
			t.Errorf("被裁的一步不算失败：%+v", m.ToolResult)
		}
		if strings.Contains(m.ToolResult.Content, "LOG_LEVEL") || strings.Contains(m.ToolResult.Content, "web-1 Running") {
			t.Errorf("降级后回放给模型的历史里不该有旧结果：%q", m.ToolResult.Content)
		}
		if !strings.HasPrefix(m.ToolResult.Content, "这一步的结果已不保留") {
			t.Errorf("被裁的一步写原因：%q", m.ToolResult.Content)
		}
	}
	if strings.Join(calls, ",") != "c1,c2" || strings.Join(results, ",") != "c1,c2" {
		t.Errorf("调用与结果要成对：calls=%v results=%v", calls, results)
	}
	// 阳性对照：权限照旧时原样回放
	for _, m := range s.replayMessages(context.Background(), msgs.saved, allowEverything, time.Now()) {
		if m.ToolResult != nil && m.ToolResult.CallID == "c1" && !strings.Contains(m.ToolResult.Content, "LOG_LEVEL") {
			t.Errorf("有权限时原样回放：%q", m.ToolResult.Content)
		}
	}
	// 过了保留期：内容档换成原因，形状档照旧
	for _, m := range s.replayMessages(context.Background(), msgs.saved, allowEverything, time.Now().Add(31*24*time.Hour)) {
		if m.ToolResult == nil {
			continue
		}
		switch m.ToolResult.CallID {
		case "c1":
			if !strings.Contains(m.ToolResult.Content, "保留期") {
				t.Errorf("内容档过期：%q", m.ToolResult.Content)
			}
		case "c2":
			if m.ToolResult.Content != wrapToolResult("web-1 Running") {
				t.Errorf("形状档不过期：%q", m.ToolResult.Content)
			}
		}
	}
}

// 对话经底座：内容档的调用记审计（经由这个对话、提问人本人），形状档不记；模型写的回答照常给（降级不裁）
func TestChatAuditsThroughBase(t *testing.T) {
	model := &scriptedLLM{rounds: [][]*llm.Chunk{
		{callWith("c1", "query_cluster", `{"action":"get"}`), callWith("c2", "query_cluster", `{"action":"list"}`), done(1, 1)},
		{text("看完了"), done(1, 1)},
	}}
	reg := leveledTools()
	audit := &memAuditSink{}
	base, err := toolbase.NewToolBase(reg, audit, toolbase.Options{})
	if err != nil {
		t.Fatal(err)
	}
	msgs := &memMsgRepo{}
	s := &aiServiceImpl{providerRepo: &usageProviderRepo{}, msgRepo: msgs, convRepo: memConvRepo{}, tools: reg, base: base,
		newClient: func(llm.Config) (llm.LLMClient, error) { return model, nil }}
	runChatWith(t, s, testCaller(), []llm.Message{{Role: "user", Content: "看看"}})
	if len(audit.rows) != 1 || audit.rows[0].Resource != "ai_tool" || audit.rows[0].UserID != 7 || !strings.Contains(audit.rows[0].RequestBody, `"via":"conv:7"`) {
		t.Fatalf("审计：%+v", audit.rows)
	}
	for _, m := range msgs.saved {
		if m.Role == "assistant" && m.Content == "看完了" {
			if got := (&aiServiceImpl{}).toMessage(m, func(string) bool { return false }, time.Now()); got.Content != "看完了" {
				t.Errorf("模型写的回答照常显示：%q", got.Content)
			}
		}
	}
}

// 分析的调查步骤：凭据档不执行、不交给 AI，步骤里只记原因、类别与「到资源页查看」的对象；内容档带权限与档。
// 阳性对照：内容档的原文交给了模型
func TestAnalysisStepsWithholdS2(t *testing.T) {
	secretReads = 0
	reg := leveledTools()
	base := testBase(t, reg)
	s := &aiServiceImpl{tools: reg, base: base}
	caller := toolbase.Caller{Actor: toolbase.SystemActor(2), Channel: toolbase.ChannelAnalysis, Allow: allowEverything, Via: toolbase.ViaIncident("inc-1")}
	exec := func(ctx context.Context, tc *llm.ToolCall) (toolOutput, error) {
		res, err := s.invokeTool(ctx, caller, "c1", tc)
		if err != nil {
			return toolOutput{}, err
		}
		return toolOutput{Text: res.ForModel, Access: res.Access, Label: res.Label, Keep: res.Keep}, nil
	}
	model := &scriptedLLM{rounds: [][]*llm.Chunk{
		{callWith("c1", "query_cluster", `{"action":"get_logs"}`), callWith("c2", "query_cluster", `{"action":"get"}`), done(1, 1)},
		{text("报告"), done(1, 1)},
	}}
	out, err := runToolLoop(context.Background(), model, exec, loopParams{SystemPrompt: "s", UserPrompt: "u", MaxRounds: 3, Tools: base.Definitions(caller), MaxToolResult: 1000})
	if err != nil {
		t.Fatal(err)
	}
	sawContent := false
	for _, m := range model.requests[1].Messages {
		if m.ToolResult != nil && strings.Contains(m.ToolResult.Content, secretText) {
			t.Errorf("模型收到了凭据档原文")
		}
		if m.ToolResult != nil && strings.Contains(m.ToolResult.Content, "LOG_LEVEL") {
			sawContent = true
		}
	}
	if !sawContent || secretReads != 0 {
		t.Fatalf("阳性对照：内容档交给了模型=%v；凭据档执行了 %d 次", sawContent, secretReads)
	}
	calls := out.Steps[0].ToolCalls
	if calls[0].ResultSummary != "" || calls[0].Withheld == nil || calls[0].Withheld.Reason != toolbase.WithheldCeiling || calls[0].Withheld.ViewAt == nil ||
		calls[0].Access == nil || calls[0].Access.Sensitivity != toolkit.S2Credential || calls[0].Label != toolkit.LabelContainerLogs {
		t.Errorf("凭据档的步：%+v", calls[0])
	}
	if !strings.Contains(calls[1].ResultSummary, "LOG_LEVEL") || calls[1].Access.Permission != toolkit.PermWorkloadEnvRead || calls[1].Label != toolkit.LabelWorkloadObject {
		t.Errorf("内容档的步：%+v", calls[1])
	}
	b, _ := json.Marshal(out.Steps)
	if strings.Contains(string(b), secretText) {
		t.Errorf("存进报告的步骤里有凭据档原文：%s", b)
	}
}

// 分析请求没说是分析还是复盘：不执行
func TestAnalyzeRequiresChannel(t *testing.T) {
	s := &aiServiceImpl{}
	if _, err := s.Analyze(context.Background(), &AnalyzeRequest{ClusterID: "c1"}); err == nil || !strings.Contains(err.Error(), "通道") {
		t.Errorf("err = %v", err)
	}
}
