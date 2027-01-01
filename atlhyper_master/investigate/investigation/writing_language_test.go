package investigation

import (
	"context"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

type fixedLanguage struct {
	lang string
	err  error
}

func (f fixedLanguage) Current(context.Context) (string, error) { return f.lang, f.err }

type recordingComplete struct {
	*mockAIService
	req *ai.CompleteRequest
}

func (r *recordingComplete) Complete(ctx context.Context, req *ai.CompleteRequest) (*ai.CompleteResult, error) {
	r.req = req
	return r.mockAIService.Complete(ctx, req)
}

// 深度分析、复盘起草、后台摘要按设置的语言写：语言那一行在用户消息末尾，系统提示词逐字不变；读不到设置时按中文写
func TestWritingLanguageFollowsSetting(t *testing.T) {
	analysis := func(src casefile.WritingLanguageSource) *ai.AnalyzeRequest {
		svc := &recordingAIService{mockAIService: newMockAIService(`{}`)}
		e := NewEnricher(casefile.Sources{IncidentRepo: &casefiletest.MockIncidentRepo{Incident: casefiletest.MakeTestIncident(), Entities: casefiletest.MakeTestEntities(), Timeline: casefiletest.MakeTestTimeline()}, ReportRepo: &casefiletest.HistoryReportRepo{}}, svc)
		e.sources.AnalysisLevel, e.sources.AnalysisAllow = 2, casefiletest.AllowAll
		if src != nil {
			e.SetWritingLanguage(src)
		}
		if err := e.runAnalysis(context.Background(), AnalysisRequest{IncidentID: "inc-test-001", Trigger: aiops.TriggerManual, Note: "补充"}); err != nil {
			t.Fatal(err)
		}
		return svc.req
	}
	ja, zh := analysis(fixedLanguage{lang: "ja"}), analysis(nil)
	if !strings.HasSuffix(ja.UserPrompt, "用日本語写，技术术语、对象名与命令保留原文。") || !strings.Contains(zh.UserPrompt, "用中文写") {
		t.Errorf("深度分析的语言行：\n%s\n---\n%s", ja.UserPrompt[len(ja.UserPrompt)-120:], zh.UserPrompt[len(zh.UserPrompt)-120:])
	}
	en := analysis(fixedLanguage{lang: "en"})
	if !strings.HasSuffix(en.UserPrompt, "用English写，技术术语、对象名与命令保留原文。") {
		t.Errorf("深度分析没有要求用英文写：\n%s", en.UserPrompt[len(en.UserPrompt)-120:])
	}
	if ja.SystemPrompt != zh.SystemPrompt || en.SystemPrompt != zh.SystemPrompt {
		t.Error("系统提示词随语言变了")
	}
	if failed := analysis(fixedLanguage{err: context.DeadlineExceeded}); !strings.Contains(failed.UserPrompt, "用中文写") {
		t.Error("读不到设置时按中文写")
	}

	pm := &recordingPostmortemAI{mockAIService: newMockAIService("")}
	e := NewEnricher(casefile.Sources{IncidentRepo: casefiletest.SandboxIncident(), ReportRepo: &casefiletest.HistoryReportRepo{}}, pm)
	e.sources.AnalysisLevel, e.sources.AnalysisAllow = 2, casefiletest.AllowAll
	e.SetWritingLanguage(fixedLanguage{lang: "ja"})
	if _, err := e.DraftPostmortem(context.Background(), "inc-1", model.PostmortemTimes{}, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(pm.req.UserPrompt, "用日本語写") || strings.Contains(pm.req.SystemPrompt, "日本語") {
		t.Errorf("复盘起草：%s", pm.req.UserPrompt[len(pm.req.UserPrompt)-80:])
	}

	bg := &recordingComplete{mockAIService: newMockAIService(throttleSummary)}
	e = NewEnricher(casefile.Sources{IncidentRepo: &casefiletest.MockIncidentRepo{Incident: casefiletest.MakeTestIncident(), Entities: casefiletest.MakeTestEntities(), Timeline: casefiletest.MakeTestTimeline()}}, bg)
	e.SetWritingLanguage(fixedLanguage{lang: "ja"})
	if _, err := e.Summarize(context.Background(), "inc-test-001"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(bg.req.UserPrompt, "用日本語写") || strings.Contains(bg.req.SystemPrompt, "日本語") {
		t.Errorf("后台摘要：%s", bg.req.UserPrompt[len(bg.req.UserPrompt)-80:])
	}
}
