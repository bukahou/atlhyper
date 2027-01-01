package investigation

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	aitools "AtlHyper/atlhyper_master/investigate/ai/tools"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/investigate/investigation/report"
	"AtlHyper/atlhyper_master/investigate/investigation/report/reporttest"
	"AtlHyper/atlhyper_master/resolve/actions"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/cluster"
)

// codeScriptedAI 像真的模型一样：读过一段代码，先交代码两栏，再交报告
type codeScriptedAI struct {
	*mockAIService
	system string
	parts  []string
}

func (s *codeScriptedAI) Analyze(ctx context.Context, req *ai.AnalyzeRequest) (*ai.AnalyzeResult, error) {
	s.system = req.System(func(string) bool { return true })
	for _, p := range req.ReportParts {
		s.parts = append(s.parts, p.Name())
	}
	aitools.SeenCodeIn(req.Run).Add("example-org/example-repo", reporttest.CodeSHA) // 读代码的工具记下的
	if _, err := req.ReportParts[0].Call(ctx, req.ClusterID, casefiletest.AllowAll, []byte(reporttest.CodeColumnsJSON(reporttest.GoodLocation, reporttest.GoodFix))); err != nil {
		return nil, err
	}
	if _, err := req.Finish.Call(ctx, req.ClusterID, casefiletest.AllowAll, []byte(reporttest.GoodReport)); err != nil {
		return nil, err
	}
	return &ai.AnalyzeResult{End: ai.EndSubmitted, Finished: true, ProviderName: "p", Model: "m"}, nil
}

// 深度分析：交代码两栏的工具与交报告一起给，系统提示词点名它；先交的两栏随报告存进 findings
func TestRunAnalysis_CodeFindingsSavedWithReport(t *testing.T) {
	repo := &casefiletest.MockIncidentRepo{Incident: casefiletest.MakeTestIncident(), Entities: casefiletest.MakeTestEntities(), Timeline: casefiletest.MakeTestTimeline()}
	reports := &casefiletest.CaptureReportRepo{}
	svc := &codeScriptedAI{mockAIService: newMockAIService(`{}`)}
	e := NewEnricher(casefile.Sources{IncidentRepo: repo, ReportRepo: reports}, svc)
	if err := e.runAnalysis(context.Background(), AnalysisRequest{IncidentID: "inc-test-001", Trigger: aiops.TriggerManual}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(svc.parts, ",") != report.CodeFindingsToolName {
		t.Errorf("先交的部分：%v", svc.parts)
	}
	if !strings.Contains(svc.system, "用 "+report.CodeFindingsToolName+" 交，先交它再交报告") {
		t.Errorf("系统提示词要点名交代码两栏的工具：\n%s", svc.system)
	}
	if len(reports.Saved) != 1 {
		t.Fatalf("存了 %d 份报告", len(reports.Saved))
	}
	var f model.InvestigationFindings
	if err := json.Unmarshal([]byte(reports.Saved[0].Findings), &f); err != nil {
		t.Fatal(err)
	}
	if len(f.CodeLocations) != 1 || f.CodeLocations[0].Revision != reporttest.CodeSHA || len(f.CodeFixes) != 1 || f.Summary == "" {
		t.Errorf("findings：%s", reports.Saved[0].Findings)
	}
}

// 深度分析的交报告工具用方案模块核对，按事件所在的集群
func TestRunAnalysis_ReportChecksTargetsWithPlanModule(t *testing.T) {
	repo := &casefiletest.MockIncidentRepo{Incident: casefiletest.MakeTestIncident(), Entities: casefiletest.MakeTestEntities(), Timeline: casefiletest.MakeTestTimeline()}
	snap := reporttest.SandboxSnap()
	snap.Deployments[0].Summary.Namespace, snap.Deployments[0].Summary.Name = "demo", "web-app"
	snap.Deployments[0].Template.Containers = []cluster.ContainerDetail{{Name: "app"}}
	sink := &checkingSink{snap: snap}
	e := NewEnricher(casefile.Sources{IncidentRepo: repo, ReportRepo: &casefiletest.CaptureReportRepo{}}, &scriptedAIService{mockAIService: newMockAIService(`{}`), report: liveShapedReport})
	e.SetPlanSink(sink)
	err := e.runAnalysis(context.Background(), AnalysisRequest{IncidentID: "inc-test-001", Trigger: aiops.TriggerManual})
	if !errors.Is(err, toolkit.ErrInvalidParams) || !strings.Contains(err.Error(), "web") {
		t.Fatalf("容器 web 不在对象里，报告要被退回：%v", err)
	}
	if len(sink.calls) != 1 || sink.calls[0] != "cluster-1|demo/deployment/web-app" {
		t.Errorf("按事件所在的集群核对：%v", sink.calls)
	}
	if len(sink.got) != 0 {
		t.Errorf("被退回的报告不建方案：%+v", sink.got)
	}
}

// checkingSink 方案模块：收建议，也按给定的快照、用方案模块同一套规则核对对象与容器
type checkingSink struct {
	proposalSink
	snap  *cluster.ClusterSnapshot
	calls []string // 收到的「集群|对象」
}

func (s *checkingSink) CheckTarget(clusterID string, c model.PlanChange) (model.ChangeTargetCheck, error) {
	s.calls = append(s.calls, clusterID+"|"+c.EntityKey())
	return actions.TargetInSnapshot(s.snap, c), nil
}

// 模型只输出文字、没有交报告：记失败（ai_no_report），不把文字当成报告存下
func TestRunAnalysis_TextWithoutReportFails(t *testing.T) {
	repo := &casefiletest.MockIncidentRepo{Incident: casefiletest.MakeTestIncident(), Entities: casefiletest.MakeTestEntities(), Timeline: casefiletest.MakeTestTimeline()}
	reports := &casefiletest.CaptureReportRepo{}
	e := NewEnricher(casefile.Sources{IncidentRepo: repo, ReportRepo: reports}, &textOnlyAIService{newMockAIService(`{}`)})
	err := e.runAnalysis(context.Background(), AnalysisRequest{IncidentID: "inc-test-001", Trigger: "manual"})
	if !errors.Is(err, ai.ErrNoReport) || ai.ErrorCode(err) != ai.CodeNoReport {
		t.Errorf("应记没交报告：%v", err)
	}
	if len(reports.Saved) != 0 {
		t.Errorf("不应存下报告：%d", len(reports.Saved))
	}
}

type textOnlyAIService struct{ *mockAIService }

func (s *textOnlyAIService) Analyze(context.Context, *ai.AnalyzeRequest) (*ai.AnalyzeResult, error) {
	return &ai.AnalyzeResult{Response: `{"failureExtent": "none", "summary":"s","rootCauseAnalysis":"r"}`, ProviderName: "p", Model: "m"}, nil
}

// liveShapedReport 改了字段顺序之后 claude-haiku-5-5 在 strict 下实际交上来的形状（合成的测试内容）：
// 字段按结构体顺序，改动里带着容器与改成多少
const liveShapedReport = `{"failureExtent": "none", "summary": "Deployment demo/web-app 的容器 web 最近 1 小时因内存超限被终止 12 次，当前 limits.memory 为 32Mi。",
 "causes": {"direct": {"statement":"容器 web 反复被内存超限终止","entityKey":"demo/deployment/web-app","confidence":0.95},
   "root": {"statement":"容器 web 的 limits.memory 为 32Mi，低于运行所需","entityKey":"demo/deployment/web-app","confidence":0.8}, "gap": ""},
 "confirmed": [{"statement":"容器 web 因内存超限被终止频繁发生","basis":"最近 1 小时被终止 12 次","entityKey":"demo/deployment/web-app","key":"oom-kill"}],
 "ruledOut": [], "open": [],
 "proposals": [{"title":"把容器 web 的 limits.memory 从 32Mi 提高到 64Mi","rationale":"32Mi 不够用，提高到 64Mi 以免反复被终止；requests 不改",
   "change":{"kind":"set_resources","target":{"kind":"Deployment","namespace":"demo","name":"web-app"},"container":"web","limits":{"memory":"64Mi"}}}]}`

// scriptedAIService 像真的模型一样交一份给定的报告
type scriptedAIService struct {
	*mockAIService
	report string
}

func (s *scriptedAIService) Analyze(ctx context.Context, req *ai.AnalyzeRequest) (*ai.AnalyzeResult, error) {
	if _, err := req.Finish.Call(ctx, req.ClusterID, casefiletest.AllowAll, []byte(s.report)); err != nil {
		return nil, err
	}
	return &ai.AnalyzeResult{End: ai.EndSubmitted, Finished: true, ProviderName: "p", Model: "m"}, nil
}

type proposalSink struct{ got []model.InvestigationProposal }

func (s *proposalSink) ProposeFromReport(_ context.Context, _, _ string, _ int64, proposals []model.InvestigationProposal) error {
	s.got = append(s.got, proposals...)
	return nil
}

func (s *proposalSink) ProposeForApproval(ctx context.Context, clusterID, incidentID string, reportID int64, proposals []model.InvestigationProposal) error {
	return s.ProposeFromReport(ctx, clusterID, incidentID, reportID, proposals)
}

func (s *proposalSink) SupersedeProposals(context.Context, string, string, int64) error { return nil }

func (s *proposalSink) CheckTarget(string, model.PlanChange) (model.ChangeTargetCheck, error) {
	return model.ChangeTargetCheck{Skipped: model.TargetCheckNoSnapshot}, nil
}

// 模型按发出去的顺序交上来的改动能交上，容器与改成多少原样交给方案模块
func TestRunAnalysis_WireOrderedChangeReachesPlans(t *testing.T) {
	repo := &casefiletest.MockIncidentRepo{Incident: casefiletest.MakeTestIncident(), Entities: casefiletest.MakeTestEntities(), Timeline: casefiletest.MakeTestTimeline()}
	reports := &casefiletest.CaptureReportRepo{}
	sink := &proposalSink{}
	e := NewEnricher(casefile.Sources{IncidentRepo: repo, ReportRepo: reports}, &scriptedAIService{mockAIService: newMockAIService(`{}`), report: liveShapedReport})
	e.SetPlanSink(sink)
	if err := e.runAnalysis(context.Background(), AnalysisRequest{IncidentID: "inc-test-001", Trigger: aiops.TriggerManual}); err != nil {
		t.Fatal(err)
	}
	if len(sink.got) != 1 || sink.got[0].Change == nil {
		t.Fatalf("方案模块收到的建议：%+v", sink.got)
	}
	c := sink.got[0].Change
	if c.Kind != model.ChangeSetResources || c.Container != "web" || c.Limits["memory"] != "64Mi" || len(c.Requests) != 0 || c.Validate() != nil {
		t.Errorf("改动：%+v（%v）", c, c.Validate())
	}
}

// 存下的一份：几样都在 findings 里，读回来与刚做完的一样；以前存的只有文字
func TestQuickLook_SavedAndReadBack(t *testing.T) {
	reports := &casefiletest.CaptureReportRepo{}
	e := NewEnricher(casefile.Sources{IncidentRepo: &casefiletest.MockIncidentRepo{Incident: casefiletest.MakeTestIncident(), Entities: casefiletest.MakeTestEntities(), Timeline: casefiletest.MakeTestTimeline()}, ReportRepo: reports}, newMockAIService(throttleSummary))
	made, err := e.Summarize(context.Background(), "inc-test-001")
	if err != nil {
		t.Fatal(err)
	}
	if len(reports.Saved) != 1 {
		t.Fatalf("存了 %d 份", len(reports.Saved))
	}
	saved := reports.Saved[0]
	if saved.Role != "background" || saved.RootCauseAnalysis != "内存上限不够用" || saved.Summary != "" || saved.Recommendations != "" {
		t.Fatalf("存下的：%+v", saved)
	}
	read, err := reportToSummarizeResponse(saved)
	if err != nil || !reflect.DeepEqual(read.QuickLook, made.QuickLook) || read.Text != "" {
		t.Errorf("读回来：%+v %v", read, err)
	}
	old, err := reportToSummarizeResponse(&database.AIReport{RootCauseAnalysis: "1. 现象", Summary: "变慢了", SimilarIncidents: "null", CreatedAt: time.Now()})
	if err != nil || old.QuickLook != nil || old.Text != "1. 现象\n变慢了" {
		t.Errorf("以前存的：%+v %v", old, err)
	}
}
