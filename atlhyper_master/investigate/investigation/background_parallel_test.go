package investigation

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/investigate/investigation/report/reporttest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// gatedAIService 摘要（Complete）等 release 关了才返回；深度分析像真的模型一样交一份报告
type gatedAIService struct {
	*mockAIService
	entered chan struct{} // 摘要开始调模型时关
	release chan struct{}
	once    sync.Once
}

func newGatedAI() *gatedAIService {
	return &gatedAIService{mockAIService: newMockAIService(throttleSummary),
		entered: make(chan struct{}), release: make(chan struct{})}
}

func (g *gatedAIService) Complete(ctx context.Context, req *ai.CompleteRequest) (*ai.CompleteResult, error) {
	g.once.Do(func() { close(g.entered) })
	select {
	case <-g.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return g.mockAIService.Complete(ctx, req)
}

func (g *gatedAIService) Analyze(ctx context.Context, req *ai.AnalyzeRequest) (*ai.AnalyzeResult, error) {
	if _, err := req.Finish.Call(ctx, req.ClusterID, casefiletest.AllowAll, []byte(reporttest.GoodReport)); err != nil {
		return nil, err
	}
	return &ai.AnalyzeResult{End: ai.EndSubmitted, Finished: true, ProviderName: "p", Model: "m"}, nil
}

// 摘要卡在模型那边时，深度分析照常开始并查完；摘要之后做完，两份报告都在（各自一行、不互相覆盖），
// 深度分析照旧记成 auto_escalation，这次自动调查只算一次
func TestAutoDeepAnalysis_DoesNotWaitForSummary(t *testing.T) {
	db := casefiletest.OpenResumeDB(t)
	casefiletest.CreateBudgetIncident(t, db, "inc-p")
	putBudget(t, db, &database.AIRoleBudget{Role: "background", AutoTriggerMinSeverity: "medium"})
	putBudget(t, db, analysisAuto("high", "auto"))
	svc := newGatedAI()
	e := NewEnricher(casefile.Sources{IncidentRepo: db.AIOpsIncident, ReportRepo: db.AIReport}, svc)
	bt := budgetTrigger(e, db)

	done := make(chan struct{})
	go func() {
		bt.process(triggerEvent{IncidentID: "inc-p", Severity: "high", Trigger: aiops.TriggerIncidentCreated})
		close(done)
	}()
	select {
	case <-svc.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("摘要没开始")
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("摘要卡住时工作协程不应被占住")
	}
	waitAnalysisDone(t, e, "inc-p")
	if job, ok := e.AnalysisStatus("inc-p"); !ok || job.State != JobSucceeded {
		t.Fatalf("摘要还卡着，深度分析应已查完：%+v %v", job, ok)
	}
	close(svc.release)
	bt.waitSummaries()

	reports, err := db.AIReport.ListByIncident(context.Background(), "inc-p")
	if err != nil {
		t.Fatal(err)
	}
	roles := map[string]string{}
	for _, r := range reports {
		roles[r.Role] = r.Trigger
	}
	if len(reports) != 2 || roles["background"] != aiops.TriggerIncidentCreated || roles["analysis"] != aiops.TriggerAutoEscalation {
		t.Fatalf("两份报告各一行：%v（共 %d 份）", roles, len(reports))
	}
	if n := len(autoRunsOf(reports)); n != 1 {
		t.Errorf("这次自动调查只算一次（%d 次）", n)
	}
}

// 同一起事件的摘要与深度分析同时落库：两份报告都在，内容各是各的
func TestSummaryAndAnalysisSaveConcurrently(t *testing.T) {
	db := casefiletest.OpenResumeDB(t)
	casefiletest.CreateBudgetIncident(t, db, "inc-c")
	svc := newGatedAI()
	close(svc.release)
	e := NewEnricher(casefile.Sources{IncidentRepo: db.AIOpsIncident, ReportRepo: db.AIReport}, svc)

	const rounds = 5
	errs := make(chan error, 2*rounds)
	for i := 0; i < rounds; i++ {
		go func() {
			_, err := e.SummarizeBackground(context.Background(), "inc-c", aiops.TriggerIncidentCreated)
			if errors.Is(err, ai.ErrCooldown) {
				err = nil // 同一起的摘要刚做过：冷却挡下（原有的节流）
			}
			errs <- err
		}()
		go func() {
			errs <- e.runAnalysis(context.Background(), AnalysisRequest{IncidentID: "inc-c", Trigger: aiops.TriggerAutoEscalation})
		}()
	}
	for i := 0; i < 2*rounds; i++ {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	reports, err := db.AIReport.ListByIncident(context.Background(), "inc-c")
	if err != nil {
		t.Fatal(err)
	}
	count := map[string]int{}
	for _, r := range reports {
		count[r.Role]++
		if r.Role == "background" && r.RootCauseAnalysis != "内存上限不够用" {
			t.Errorf("摘要报告被改了：%+v", r)
		}
	}
	// 摘要：同一起的冷却与缓存挡下后面几次，至少一份；深度分析每次一份
	if count["background"] < 1 || count["analysis"] != rounds {
		t.Errorf("报告：%v", count)
	}
}
