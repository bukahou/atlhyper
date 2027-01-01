package ai

import (
	"context"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/llm"
)

// 后台摘要按最低一档思考请求；深度分析与提问照默认（请求里不带思考强度）；系统提示词与用户消息照旧
func TestThinkingLevelByRole(t *testing.T) {
	analysisModel := &scriptedLLM{rounds: [][]*llm.Chunk{{text("报告"), done(1, 1)}}}
	s := &aiServiceImpl{providerRepo: &allRolesProviderRepo{}, tools: toolkit.NewRegistry(), base: testBase(t, toolkit.NewRegistry()),
		newClient: func(llm.Config) (llm.LLMClient, error) { return analysisModel, nil }}
	if _, err := s.Analyze(context.Background(), &AnalyzeRequest{ClusterID: "c1", Channel: toolbase.ChannelAnalysis, Allow: allowEverything,
		Actor: toolbase.SystemActor(2), Via: toolbase.ViaIncident("inc-1"), SystemPrompt: "系统", UserPrompt: "证据", MaxRounds: 1}); err != nil {
		t.Fatal(err)
	}
	if got := analysisModel.requests[0].Thinking; got != llm.ThinkingDefault {
		t.Errorf("深度分析照默认：%q", got)
	}

	bgModel := &scriptedLLM{rounds: [][]*llm.Chunk{{text("摘要"), done(1, 1)}}}
	s.newClient = func(llm.Config) (llm.LLMClient, error) { return bgModel, nil }
	if _, err := s.Complete(context.Background(), &CompleteRequest{Role: RoleBackground, SystemPrompt: "系统", UserPrompt: "证据"}); err != nil {
		t.Fatal(err)
	}
	req := bgModel.requests[0]
	if req.Thinking != llm.ThinkingMinimal || req.SystemPrompt != "系统" || len(req.Messages) != 1 || req.Messages[0].Content != "证据" {
		t.Errorf("后台摘要：%+v", req)
	}
	for role, want := range map[string]llm.ThinkingLevel{RoleBackground: llm.ThinkingMinimal, RoleChat: llm.ThinkingDefault, RoleAnalysis: llm.ThinkingDefault} {
		if got := thinkingFor(role); got != want {
			t.Errorf("thinkingFor(%s) = %q", role, got)
		}
	}
}
