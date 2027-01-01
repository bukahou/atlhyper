package ai

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/shared/scrub"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/command"
)

// leakyURL 一条一眼即假的带账号密码的地址
const leakyURL = "postgres://app:pa55-placeholder@db.example.com:5432/app"

// leakyTools 一个内容档的读工具：结果里带一条假连接串
func leakyTools() *toolkit.Registry {
	reg := toolkit.NewRegistry()
	reg.Register(toolkit.MustDefine(toolkit.Spec[struct{}]{
		Name: "query_logs", Description: "测试", Permission: toolkit.PermLogsRead, Sensitivity: toolkit.S1Content, Label: toolkit.LabelLogs,
		Handler: func(context.Context, string, struct{}) (string, error) {
			return `{"logs":[{"body":"dial ` + leakyURL + ` refused"}]}`, nil
		},
	}))
	return reg
}

// 对话：交给模型的、流给页面的、存进库的都是换过的那一份；计数随流、随库、随读回接口给出
func TestChatEgressScrubbed(t *testing.T) {
	model := &scriptedLLM{rounds: [][]*llm.Chunk{
		{callWith("c1", "query_logs", `{}`), done(1, 1)},
		{text("看完了"), done(1, 1)},
	}}
	reg := leakyTools()
	msgs := &memMsgRepo{}
	s := &aiServiceImpl{providerRepo: &usageProviderRepo{}, msgRepo: msgs, convRepo: memConvRepo{}, tools: reg, base: testBase(t, reg),
		newClient: func(llm.Config) (llm.LLMClient, error) { return model, nil }}
	chunks := runChatWith(t, s, testCaller(), []llm.Message{{Role: "user", Content: "最近的错误日志"}})

	if len(model.requests) != 2 {
		t.Fatalf("问了模型 %d 次", len(model.requests))
	}
	sawPlaceholder := false
	for _, m := range model.requests[1].Messages {
		if m.ToolResult == nil {
			continue
		}
		if strings.Contains(m.ToolResult.Content, "pa55-placeholder") {
			t.Errorf("模型收到了原值：%q", m.ToolResult.Content)
		}
		sawPlaceholder = sawPlaceholder || strings.Contains(m.ToolResult.Content, scrub.Placeholder(scrub.KindURLUserinfo))
	}
	if !sawPlaceholder {
		t.Error("模型那一侧没有占位（工具结果没交过去？）")
	}
	var live *ChatChunk
	for _, c := range chunks {
		if c.Type == "tool_result" {
			live = c
		}
	}
	if live == nil || strings.Contains(live.Content, "pa55-placeholder") || live.Redacted != 1 {
		t.Errorf("流里的这一步：%+v", live)
	}
	var row *database.AIMessage
	for _, m := range msgs.saved {
		if strings.Contains(m.Content, "pa55-placeholder") {
			t.Errorf("库里有原值：%+v", m)
		}
		if m.Role == "tool" {
			row = m
		}
	}
	if row == nil || row.Redactions != `[{"kind":"url_userinfo","count":1}]` {
		t.Fatalf("库里的计数：%+v", row)
	}
	got := testToMessage(row)
	b, _ := json.Marshal(got)
	if !strings.Contains(string(b), `"redacted":1`) {
		t.Errorf("读回接口没有计数：%s", b)
	}
	// 过了保留期原文清掉，计数照留
	expired := *row
	expired.CreatedAt = time.Now().Add(-31 * 24 * time.Hour)
	viewed := (&aiServiceImpl{base: s.base}).toMessage(&expired, allowEverything, time.Now())
	if viewed.ToolResult.Content != "" || viewed.ToolResult.Withheld == nil || viewed.ToolResult.Redacted != 1 {
		t.Errorf("过了保留期：%+v", viewed.ToolResult)
	}
}

// 早于兜底存下的结果（没换过）续聊回放给模型之前补过一遍
func TestReplayScrubsOldResults(t *testing.T) {
	old := &database.AIMessage{ID: 1, ConversationID: 7, Role: "tool", Sensitivity: "S1", ViewPermission: toolkit.PermLogsRead, AccessLabel: toolkit.LabelLogs,
		Content: `{"callId":"c1","name":"query_logs","content":"dial ` + leakyURL + `"}`, CreatedAt: time.Now()}
	s := &aiServiceImpl{}
	got := s.replayMessages(context.Background(), []*database.AIMessage{old}, allowEverything, time.Now())
	tr := got[0].ToolResult
	if tr == nil || strings.Contains(tr.Content, "pa55-placeholder") || !strings.Contains(tr.Content, scrub.Placeholder(scrub.KindURLUserinfo)) {
		t.Errorf("回放：%+v", tr)
	}
}

// 深度分析的调查步骤带计数；交给模型的结果换过
func TestAnalysisStepRecordsRedactions(t *testing.T) {
	reg := leakyTools()
	base := testBase(t, reg)
	s := &aiServiceImpl{tools: reg, base: base}
	caller := toolbase.Caller{Actor: toolbase.SystemActor(2), Channel: toolbase.ChannelAnalysis, Allow: allowEverything, Via: toolbase.ViaIncident("inc-1")}
	exec := func(ctx context.Context, tc *llm.ToolCall) (toolOutput, error) {
		res, err := s.invokeTool(ctx, caller, "c1", tc)
		if err != nil {
			return toolOutput{}, err
		}
		return toolOutput{Text: res.ForModel, Access: res.Access, Label: res.Label, Keep: res.Keep, Redactions: res.Redactions}, nil
	}
	model := &scriptedLLM{rounds: [][]*llm.Chunk{
		{callWith("c1", "query_logs", `{}`), done(1, 1)},
		{text("报告"), done(1, 1)},
	}}
	out, err := runToolLoop(context.Background(), model, exec, loopParams{SystemPrompt: "s", UserPrompt: "u", MaxRounds: 3, Tools: base.Definitions(caller), MaxToolResult: 1000})
	if err != nil {
		t.Fatal(err)
	}
	rec := out.Steps[0].ToolCalls[0]
	if strings.Contains(rec.ResultSummary, "pa55-placeholder") || scrub.Total(rec.Redactions) != 1 {
		t.Errorf("步骤：%+v", rec)
	}
	b, _ := json.Marshal(out.Steps)
	if !strings.Contains(string(b), `"redactions":[{"kind":"url_userinfo","count":1}]`) {
		t.Errorf("存进报告的步骤没有计数：%s", b)
	}
}

// allRolesProviderRepo 对话、分析、后台三个角色都由同一个提供商担任
type allRolesProviderRepo struct{ usageProviderRepo }

func (r *allRolesProviderRepo) List(context.Context) ([]*database.AIProvider, error) {
	return []*database.AIProvider{{ID: 1, Name: "p", Provider: "openai", Model: "m", Roles: []string{RoleChat, RoleAnalysis, RoleBackground}}}, nil
}

// 深度分析与后台摘要的用户消息（事件证据里有原文）交给模型之前过兜底；系统提示词与流程不变
func TestPromptsScrubbedBeforeModel(t *testing.T) {
	prompt := "证据：链路错误信息 dial " + leakyURL + " refused"

	analysisModel := &scriptedLLM{rounds: [][]*llm.Chunk{{text("报告"), done(1, 1)}}}
	s := &aiServiceImpl{providerRepo: &allRolesProviderRepo{}, tools: toolkit.NewRegistry(), base: testBase(t, toolkit.NewRegistry()),
		newClient: func(llm.Config) (llm.LLMClient, error) { return analysisModel, nil }}
	res, err := s.Analyze(context.Background(), &AnalyzeRequest{ClusterID: "c1", Channel: toolbase.ChannelAnalysis, Allow: allowEverything,
		Actor: toolbase.SystemActor(2), Via: toolbase.ViaIncident("inc-1"), SystemPrompt: "系统", UserPrompt: prompt, MaxRounds: 1})
	if err != nil || res.Response != "报告" {
		t.Fatalf("分析：%+v %v", res, err)
	}
	user := analysisModel.requests[0].Messages[0].Content
	if strings.Contains(user, "pa55-placeholder") || !strings.Contains(user, scrub.Placeholder(scrub.KindURLUserinfo)) {
		t.Errorf("分析的用户消息：%q", user)
	}

	bgModel := &scriptedLLM{rounds: [][]*llm.Chunk{{text("摘要"), done(1, 1)}}}
	s.newClient = func(llm.Config) (llm.LLMClient, error) { return bgModel, nil }
	if _, err := s.Complete(context.Background(), &CompleteRequest{SystemPrompt: "系统", UserPrompt: prompt}); err != nil {
		t.Fatal(err)
	}
	user = bgModel.requests[0].Messages[0].Content
	if strings.Contains(user, "pa55-placeholder") || !strings.Contains(user, scrub.Placeholder(scrub.KindURLUserinfo)) {
		t.Errorf("后台摘要的用户消息：%q", user)
	}
}

// narrowingTools 一个经「Agent」的读工具：结果按名单去掉了 3 个日志属性、1 行（记在这次调用的 Invocation 上）
func narrowingTools() *toolkit.Registry {
	reg := toolkit.NewRegistry()
	reg.Register(toolkit.MustDefine(toolkit.Spec[struct{}]{
		Name: "query_logs", Description: "测试", Permission: toolkit.PermLogsRead, Sensitivity: toolkit.S1Content, Label: toolkit.LabelLogs,
		Handler: func(ctx context.Context, _ string, _ struct{}) (string, error) {
			inv, _ := toolkit.InvocationFrom(ctx)
			inv.RecordNarrowed(command.Narrowing{Attributes: 3, Rows: 1})
			return `{"logs":[{"body":"ok","droppedAttributes":3}]}`, nil
		},
	}))
	return reg
}

// 按名单去掉了什么：随流、随库、随读回接口、随调查步骤给出（页面的步骤上看得到）
func TestNarrowingCountsReachPage(t *testing.T) {
	model := &scriptedLLM{rounds: [][]*llm.Chunk{{callWith("c1", "query_logs", `{}`), done(1, 1)}, {text("好"), done(1, 1)}}}
	reg := narrowingTools()
	msgs := &memMsgRepo{}
	s := &aiServiceImpl{providerRepo: &usageProviderRepo{}, msgRepo: msgs, convRepo: memConvRepo{}, tools: reg, base: testBase(t, reg),
		newClient: func(llm.Config) (llm.LLMClient, error) { return model, nil }}
	chunks := runChatWith(t, s, testCaller(), []llm.Message{{Role: "user", Content: "日志"}})
	want := command.Narrowing{Attributes: 3, Rows: 1}
	var live *ChatChunk
	for _, c := range chunks {
		if c.Type == "tool_result" {
			live = c
		}
	}
	if live == nil || live.Narrowed == nil || *live.Narrowed != want {
		t.Errorf("流：%+v", live)
	}
	var row *database.AIMessage
	for _, m := range msgs.saved {
		if m.Role == "tool" {
			row = m
		}
	}
	if row == nil || row.Narrowed != `{"attributes":3,"fields":0,"rows":1}` {
		t.Fatalf("库：%+v", row)
	}
	b, _ := json.Marshal(testToMessage(row))
	if !strings.Contains(string(b), `"narrowed":{"attributes":3,"fields":0,"rows":1}`) {
		t.Errorf("读回：%s", b)
	}

	base := testBase(t, reg)
	caller := toolbase.Caller{Actor: toolbase.SystemActor(2), Channel: toolbase.ChannelAnalysis, Allow: allowEverything, Via: toolbase.ViaIncident("inc-1")}
	res, err := base.Invoke(context.Background(), caller, toolbase.Call{ClusterID: "c1", Name: "query_logs", Params: `{}`})
	if err != nil {
		t.Fatal(err)
	}
	rec := stepRecord(llm.ToolCall{Name: "query_logs"}, res.ForModel, nil, toolOutput{Text: res.ForModel, Access: res.Access, Keep: res.Keep, Narrowed: res.Narrowed})
	if rec.Narrowed == nil || *rec.Narrowed != want {
		t.Errorf("调查步骤：%+v", rec)
	}
}

// 深度分析里没写对象的读取（按链路编号查日志）：审计的对象记成分析的那起事件
func TestAnalyzeAuditTargetIsTheIncident(t *testing.T) {
	model := &scriptedLLM{rounds: [][]*llm.Chunk{{callWith("c1", "query_logs", `{}`), done(1, 1)}, {text("报告"), done(1, 1)}}}
	reg := narrowingTools()
	sink := &memAuditSink{}
	base, err := toolbase.NewToolBase(reg, sink, toolbase.Options{ContentRetention: 30 * 24 * time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	s := &aiServiceImpl{providerRepo: &allRolesProviderRepo{}, tools: reg, base: base,
		newClient: func(llm.Config) (llm.LLMClient, error) { return model, nil }}
	if _, err := s.Analyze(context.Background(), &AnalyzeRequest{ClusterID: "c1", Channel: toolbase.ChannelAnalysis, Allow: allowEverything, IncidentID: "inc-1",
		Actor: toolbase.SystemActor(2), Via: toolbase.ViaIncident("inc-1"), SystemPrompt: "系统", UserPrompt: "证据", MaxRounds: 2}); err != nil {
		t.Fatal(err)
	}
	if len(sink.rows) != 1 || sink.rows[0].Target == nil || sink.rows[0].Target.Kind != toolkit.RefIncident || sink.rows[0].Target.Name != "inc-1" {
		t.Fatalf("审计的对象：%+v", sink.rows)
	}
}
