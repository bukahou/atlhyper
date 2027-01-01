package ai

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/prompts"
	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/llm"
)

// whenTools 一个返回 UTC 时间的读工具
func whenTools() *toolkit.Registry {
	reg := toolkit.NewRegistry()
	reg.Register(toolkit.MustDefine(toolkit.Spec[struct{}]{
		Name: "get_recent_incidents", Description: "测试", Permission: toolkit.PermAIOpsRead, Sensitivity: toolkit.S0Shape,
		Handler: func(context.Context, string, struct{}) (string, error) {
			return `{"startedAt":"2026-12-07T13:07:00Z"}`, nil
		},
	}))
	return reg
}

func toolResultsOf(req *llm.Request) string {
	var b strings.Builder
	for _, m := range req.Messages {
		if m.ToolResult != nil {
			b.WriteString(m.ToolResult.Content)
		}
	}
	return b.String()
}

// 对话：工具返回的时间换到提问人的时区、带偏移；提问时那一行的「现在」也带偏移
func TestChat_ToolTimesInAskerZone(t *testing.T) {
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Skip("没有时区数据")
	}
	model := &scriptedLLM{rounds: [][]*llm.Chunk{{callWith("c1", "get_recent_incidents", `{}`), done(1, 1)}, {text("好"), done(1, 1)}}}
	reg := whenTools()
	s := &aiServiceImpl{providerRepo: &usageProviderRepo{}, msgRepo: &memMsgRepo{}, convRepo: memConvRepo{}, tools: reg, base: testBase(t, reg),
		newClient: func(llm.Config) (llm.LLMClient, error) { return model, nil }}
	ch, err := s.Chat(context.Background(), &ChatRequest{ConversationID: 7, ClusterID: "c1", Message: "最近有事件吗", TimeZone: tokyo, Allow: allowEverything})
	if err != nil {
		t.Fatal(err)
	}
	for range ch {
	}
	if len(model.requests) != 2 {
		t.Fatalf("问了模型 %d 次", len(model.requests))
	}
	if got := toolResultsOf(model.requests[1]); !strings.Contains(got, "2026-12-07T22:07:00+09:00") || strings.Contains(got, "13:07:00Z") {
		t.Errorf("工具返回换到提问人的时区：%q", got)
	}
	first := model.requests[0].Messages[len(model.requests[0].Messages)-1].Content
	if !strings.Contains(first, "+09:00，时区 Asia/Tokyo") {
		t.Errorf("提问时的现在带偏移：%q", first)
	}
}

// 深度分析 / 复盘起草：工具返回的时间换到请求给的显示时区
func TestAnalyze_ToolTimesInDisplayZone(t *testing.T) {
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Skip("没有时区数据")
	}
	model := &scriptedLLM{rounds: [][]*llm.Chunk{{callWith("c1", "get_recent_incidents", `{}`), done(1, 1)}, {text("报告"), done(1, 1)}}}
	reg := whenTools()
	s := &aiServiceImpl{providerRepo: &allRolesProviderRepo{}, tools: reg, base: testBase(t, reg),
		newClient: func(llm.Config) (llm.LLMClient, error) { return model, nil }}
	if _, err := s.Analyze(context.Background(), &AnalyzeRequest{ClusterID: "c1", Channel: toolbase.ChannelAnalysis, Allow: allowEverything,
		Actor: toolbase.SystemActor(2), Via: toolbase.ViaIncident("inc-1"), SystemPrompt: "系统", UserPrompt: "查", MaxRounds: 2, TimeZone: tokyo}); err != nil {
		t.Fatal(err)
	}
	if got := toolResultsOf(model.requests[1]); !strings.Contains(got, "2026-12-07T22:07:00+09:00") {
		t.Errorf("工具返回换到显示时区：%q", got)
	}
	_ = prompts.AskerLine
}
