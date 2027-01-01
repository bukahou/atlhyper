package investigation

import (
	"context"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/ai/prompts"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/shared/model"
)

// promptCapturingAIService 记下交给模型的请求，不交复盘稿
type promptCapturingAIService struct {
	*mockAIService
	req *ai.AnalyzeRequest
}

func (s *promptCapturingAIService) Analyze(_ context.Context, req *ai.AnalyzeRequest) (*ai.AnalyzeResult, error) {
	s.req = req
	return &ai.AnalyzeResult{Model: "m"}, nil
}

// fakePolicyDescriber 按集群与严重度给出的通知策略
type fakePolicyDescriber struct {
	lines             []string
	cluster, severity string
}

func (f *fakePolicyDescriber) DescribeIncidentPolicy(_ context.Context, clusterID, severity string) ([]string, error) {
	f.cluster, f.severity = clusterID, severity
	return f.lines, nil
}

// 起草复盘：这起事件适用的通知策略放进每次的用户消息，系统提示词不变
func TestDraftPostmortem_CarriesNotifyPolicy(t *testing.T) {
	repo := &casefiletest.MockIncidentRepo{Incident: casefiletest.MakeTestIncident(), Entities: casefiletest.MakeTestEntities(), Timeline: casefiletest.MakeTestTimeline()}
	svc := &promptCapturingAIService{mockAIService: newMockAIService(`{}`)}
	e := NewEnricher(casefile.Sources{IncidentRepo: repo}, svc)
	describer := &fakePolicyDescriber{lines: []string{"开立（警告）：不发", "升级为事件：发「触发」"}}
	e.SetNotifyPolicy(describer)
	_, _ = e.DraftPostmortem(context.Background(), "inc-test-001", model.PostmortemTimes{}, nil)
	if svc.req == nil {
		t.Fatal("没有调用模型")
	}
	if !strings.Contains(svc.req.UserPrompt, "[通知策略") || !strings.Contains(svc.req.UserPrompt, "- 开立（警告）：不发") ||
		!strings.Contains(svc.req.UserPrompt, "- 升级为事件：发「触发」") {
		t.Errorf("用户消息里应有这起事件的通知策略：\n%s", svc.req.UserPrompt)
	}
	if describer.cluster != casefiletest.MakeTestIncident().ClusterID || describer.severity != casefiletest.MakeTestIncident().Severity {
		t.Errorf("应按这起事件的集群与严重度取策略：%+v", describer)
	}
	system := svc.req.SystemPrompt

	// 阳性对照：配置变了，材料跟着变；系统提示词逐字不变
	describer.lines = []string{"警告反复：24 小时内第 5 次发生时发「反复」"}
	_, _ = e.DraftPostmortem(context.Background(), "inc-test-001", model.PostmortemTimes{}, nil)
	if !strings.Contains(svc.req.UserPrompt, "第 5 次发生时发「反复」") || strings.Contains(svc.req.UserPrompt, "开立（警告）：不发") {
		t.Errorf("策略变了用户消息应跟着变：\n%s", svc.req.UserPrompt)
	}
	if svc.req.SystemPrompt != system {
		t.Error("系统提示词应逐字稳定")
	}
}

// 读不到通知策略时照实写
func TestPostmortemUserPrompt_NoPolicy(t *testing.T) {
	p := prompts.BuildPostmortemUserPrompt(&prompts.IncidentPromptContext{}, prompts.PostmortemTimes{}, "", nil)
	if !strings.Contains(p, "读不到这起事件适用的通知策略") {
		t.Errorf("没有策略时应写明读不到：\n%s", p)
	}
}
