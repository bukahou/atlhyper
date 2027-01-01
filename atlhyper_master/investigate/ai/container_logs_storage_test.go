package ai

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"

	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/store/database"
)

// containerLogText 读容器日志「读到」的正文（一眼即假的占位）
const containerLogText = "container-log-line <REDACTED>-placeholder"

// containerLogTools 读容器日志是内容档（同 query_cluster 的 get_logs），另一种内容档作阳性对照
func containerLogTools() *toolkit.Registry {
	type params struct {
		Action string `json:"action" jsonschema:"动作"`
	}
	reg := toolkit.NewRegistry()
	reg.Register(toolkit.MustDefine(toolkit.Spec[params]{
		Name: "query_cluster", Description: "测试", Permission: toolkit.PermWorkloadEnvRead,
		Cases: []toolkit.AccessCase{
			{When: map[string]string{"action": "get_logs"}, Access: toolkit.Access{Permission: toolkit.PermPodLogsRead, Sensitivity: toolkit.S1Content}, Label: toolkit.LabelContainerLogs},
			{When: map[string]string{"action": "describe"}, Access: toolkit.Access{Permission: toolkit.PermWorkloadEnvRead, Sensitivity: toolkit.S1Content}, Label: toolkit.LabelWorkloadObject},
			{When: map[string]string{"action": "get"}, Access: toolkit.Access{Permission: toolkit.PermWorkloadEnvRead, Sensitivity: toolkit.S1Content}, Label: toolkit.LabelWorkloadObject},
		},
		Refine: func(s *jsonschema.Schema) { s.Properties["action"].Enum = []any{"get_logs", "get", "describe"} },
		Handler: func(_ context.Context, _ string, p params) (string, error) {
			switch p.Action {
			case "get_logs":
				return containerLogText, nil
			case "describe": // 结果里有一部分是容器日志：库里存去掉日志的一份
				return toolkit.WithStored("exit 137; "+containerLogText, "exit 137; not stored")
			}
			return "env: LOG_LEVEL=debug", nil
		},
	}))
	return reg
}

// 对话：容器日志的正文交给模型、流给页面，库里只存占位（原因 sensitivity，带档与权限）；读回与续聊回放都没有正文。
// 阳性对照：同一轮的另一种内容档照存原文
func TestContainerLogsNotPersistedInChat(t *testing.T) {
	model := &scriptedLLM{rounds: [][]*llm.Chunk{
		{callWith("c1", "query_cluster", `{"action":"get_logs"}`), callWith("c2", "query_cluster", `{"action":"get"}`), callWith("c3", "query_cluster", `{"action":"describe"}`), done(1, 1)},
		{text("看完了"), done(1, 1)},
	}}
	reg := containerLogTools()
	msgs := &memMsgRepo{}
	s := &aiServiceImpl{providerRepo: &usageProviderRepo{}, msgRepo: msgs, convRepo: memConvRepo{}, tools: reg, base: testBase(t, reg),
		newClient: func(llm.Config) (llm.LLMClient, error) { return model, nil }}
	chunks := runChatWith(t, s, testCaller(), []llm.Message{{Role: "user", Content: "看看 web-1 的日志"}})

	if len(model.requests) != 2 {
		t.Fatalf("问了模型 %d 次", len(model.requests))
	}
	sawLogs := false
	for _, m := range model.requests[1].Messages {
		if m.ToolResult != nil && m.ToolResult.CallID == "c1" && strings.Contains(m.ToolResult.Content, "container-log-line") && !m.ToolResult.IsError {
			sawLogs = true
		}
	}
	if !sawLogs {
		t.Fatal("模型要拿到容器日志的正文")
	}
	live := false
	for _, c := range chunks {
		if c.Type == "tool_result" && c.CallID == "c1" && strings.Contains(c.Content, "container-log-line") && c.Withheld == nil {
			live = true
		}
	}
	if !live {
		t.Error("流给页面的这一步要有正文（只在这一次显示）")
	}
	partial := false // 带日志的现状：模型拿到日志，库里存的是去掉日志的那一份
	for _, m := range model.requests[1].Messages {
		if m.ToolResult != nil && m.ToolResult.CallID == "c3" && strings.Contains(m.ToolResult.Content, "container-log-line") {
			partial = true
		}
	}
	stored := false
	for _, m := range msgs.saved {
		if m.Role == "tool" && strings.Contains(m.Content, `"c3"`) && strings.Contains(m.Content, "exit 137; not stored") && m.WithheldReason == "" {
			stored = true
		}
	}
	if !partial || !stored {
		t.Errorf("带日志的现状：模型拿到日志 %v、库里存去掉日志的 %v", partial, stored)
	}
	var logsRow, objRow *database.AIMessage
	for _, m := range msgs.saved {
		if strings.Contains(m.Content, "container-log-line") || strings.Contains(m.ToolCalls, "container-log-line") {
			t.Errorf("库里出现了容器日志的正文：%+v", m)
		}
		if m.Role == "tool" && strings.Contains(m.Content, `"c1"`) {
			logsRow = m
		}
		if m.Role == "tool" && strings.Contains(m.Content, `"c2"`) {
			objRow = m
		}
	}
	if logsRow == nil || logsRow.Sensitivity != "S1" || logsRow.ViewPermission != toolkit.PermPodLogsRead || logsRow.AccessLabel != toolkit.LabelContainerLogs || logsRow.WithheldReason != "sensitivity" {
		t.Errorf("容器日志的行：%+v", logsRow)
	}
	if objRow == nil || objRow.WithheldReason != "" || !strings.Contains(objRow.Content, "LOG_LEVEL") {
		t.Errorf("阳性对照：另一种内容档照存：%+v", objRow)
	}
	got := testToMessage(logsRow)
	if got.ToolResult == nil || got.ToolResult.Content != "" || got.ToolResult.Withheld == nil || got.ToolResult.Withheld.Reason != toolbase.WithheldSensitivity {
		t.Errorf("读回：%+v", got.ToolResult)
	}
}

// 深度分析（自动触发，没人在场）：容器日志的正文交给模型，调查步骤里只有占位；另一种内容档照存摘要
func TestContainerLogsNotPersistedInAnalysisSteps(t *testing.T) {
	reg := containerLogTools()
	base := testBase(t, reg)
	s := &aiServiceImpl{tools: reg, base: base}
	caller := toolbase.Caller{Actor: toolbase.SystemActor(2), Channel: toolbase.ChannelAnalysis, Allow: allowEverything, Via: toolbase.ViaIncident("inc-1")}
	exec := func(ctx context.Context, tc *llm.ToolCall) (toolOutput, error) {
		res, err := s.invokeTool(ctx, caller, "c1", tc)
		if err != nil {
			return toolOutput{}, err
		}
		return toolOutputOf(res), nil
	}
	model := &scriptedLLM{rounds: [][]*llm.Chunk{
		{callWith("c1", "query_cluster", `{"action":"get_logs"}`), callWith("c2", "query_cluster", `{"action":"get"}`), callWith("c3", "query_cluster", `{"action":"describe"}`), done(1, 1)},
		{text("报告"), done(1, 1)},
	}}
	out, err := runToolLoop(context.Background(), model, exec, loopParams{SystemPrompt: "s", UserPrompt: "u", MaxRounds: 3, Tools: base.Definitions(caller), MaxToolResult: 1000})
	if err != nil {
		t.Fatal(err)
	}
	sawLogs := false
	for _, m := range model.requests[1].Messages {
		if m.ToolResult != nil && strings.Contains(m.ToolResult.Content, "container-log-line") {
			sawLogs = true
		}
	}
	if !sawLogs {
		t.Fatal("自动的深度分析也要读得到容器日志")
	}
	calls := out.Steps[0].ToolCalls
	if calls[0].ResultSummary != "" || calls[0].Withheld == nil || calls[0].Withheld.Reason != toolbase.WithheldSensitivity ||
		calls[0].Access == nil || calls[0].Access.Sensitivity != toolkit.S1Content || calls[0].Label != toolkit.LabelContainerLogs || calls[0].Params != `{"action":"get_logs"}` {
		t.Errorf("容器日志的步：%+v", calls[0])
	}
	if !strings.Contains(calls[1].ResultSummary, "LOG_LEVEL") {
		t.Errorf("阳性对照：%+v", calls[1])
	}
	if calls[2].ResultSummary != "exit 137; not stored" || calls[2].Withheld != nil {
		t.Errorf("带日志的现状：步骤里存去掉日志的那一份：%+v", calls[2])
	}
	b, _ := json.Marshal(out.Steps)
	if strings.Contains(string(b), "container-log-line") {
		t.Errorf("调查步骤里有容器日志的正文：%s", b)
	}
}
