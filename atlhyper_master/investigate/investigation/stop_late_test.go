package investigation

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/investigate/investigation/report/reporttest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// lateAIService 深度分析：进了 Analyze 就报到，然后等放行（不理会取消，像不合作的依赖），放行后照常交一份报告
type lateAIService struct {
	*mockAIService
	entered chan struct{}
	release chan struct{}
}

func (s *lateAIService) Analyze(ctx context.Context, req *ai.AnalyzeRequest) (*ai.AnalyzeResult, error) {
	close(s.entered)
	<-s.release
	if _, err := req.Finish.Call(ctx, req.ClusterID, casefiletest.AllowAll, []byte(reporttest.GoodReport)); err != nil {
		return nil, err
	}
	return &ai.AnalyzeResult{End: ai.EndSubmitted, Finished: true, ProviderName: "p", Model: "m"}, nil
}

// cancelAIService 深度分析：进了 Analyze 就报到，然后等调用的上下文结束（合作的依赖），返回上下文的错误
type cancelAIService struct {
	*mockAIService
	entered chan struct{}
}

func (s *cancelAIService) Analyze(ctx context.Context, req *ai.AnalyzeRequest) (*ai.AnalyzeResult, error) {
	close(s.entered)
	<-ctx.Done()
	return nil, ctx.Err()
}

// safeReportRepo 记下存的报告（并发安全）
type safeReportRepo struct {
	database.AIReportRepository
	mu    sync.Mutex
	saved int
}

func (r *safeReportRepo) Create(_ context.Context, rep *database.AIReport) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.saved++
	rep.ID = int64(r.saved)
	return nil
}

func (r *safeReportRepo) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.saved
}

func (r *safeReportRepo) ListByIncident(context.Context, string) ([]*database.AIReport, error) {
	return nil, nil
}

// countingPlans 数收到的建议（并发安全）
type countingPlans struct {
	recordingPlanSink
	mu sync.Mutex
	n  int
}

func (s *countingPlans) ProposeFromReport(ctx context.Context, clusterID, incidentID string, reportID int64, p []model.InvestigationProposal) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.n++
	return nil
}

func (s *countingPlans) SupersedeProposals(context.Context, string, string, int64) error { return nil }

func (s *countingPlans) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.n
}

// stopTimelineRepo 数写进时间线的条数（并发安全）
type stopTimelineRepo struct {
	casefiletest.MockIncidentRepo
	added atomic.Int64
}

func (r *stopTimelineRepo) AddTimeline(context.Context, *database.AIOpsIncidentTimeline) error {
	r.added.Add(1)
	return nil
}

// 停止之后不再接深度分析（人点的与自动带出的同一个入口）
func TestEnricher_StopRejectsNewAnalysis(t *testing.T) {
	repo := &casefiletest.MockIncidentRepo{Incident: casefiletest.MakeTestIncident(), Entities: casefiletest.MakeTestEntities(), Timeline: casefiletest.MakeTestTimeline()}
	reports := &safeReportRepo{}
	e := NewEnricher(casefile.Sources{IncidentRepo: repo, ReportRepo: reports}, &scriptedAIService{mockAIService: newMockAIService(`{}`), report: reporttest.GoodReport})
	e.Stop()
	if e.TriggerAnalysis(AnalysisRequest{IncidentID: "inc-test-001", Trigger: aiops.TriggerManual}) {
		t.Fatal("停止后不应再开始深度分析")
	}
	if n := reports.count(); n != 0 {
		t.Errorf("停止后不存报告：%d", n)
	}
}

// 停止时模型还没回（不理会取消）：之后迟到的结果不存报告、不交建议
func TestEnricher_LateAnalysisAfterStopWritesNothing(t *testing.T) {
	repo := &casefiletest.MockIncidentRepo{Incident: casefiletest.MakeTestIncident(), Entities: casefiletest.MakeTestEntities(), Timeline: casefiletest.MakeTestTimeline()}
	reports := &safeReportRepo{}
	plans := &countingPlans{}
	svc := &lateAIService{mockAIService: newMockAIService(`{}`), entered: make(chan struct{}), release: make(chan struct{})}
	e := NewEnricher(casefile.Sources{IncidentRepo: repo, ReportRepo: reports}, svc)
	e.SetPlanSink(plans)
	e.stopWait = 20 * time.Millisecond
	if !e.TriggerAnalysis(AnalysisRequest{IncidentID: "inc-test-001", Trigger: aiops.TriggerAutoEscalation}) {
		t.Fatal("没开始")
	}
	<-svc.entered
	e.Stop()
	close(svc.release)
	waitAnalysisDone(t, e, "inc-test-001")
	if n, p := reports.count(), plans.count(); n != 0 || p != 0 {
		t.Errorf("停止后迟到的结果：存了 %d 份报告、交了 %d 次建议", n, p)
	}
}

// 对照：没停止时同一个模型交上来的报告照常存、建议照常交
func TestEnricher_AnalysisWithoutStopSaves(t *testing.T) {
	repo := &casefiletest.MockIncidentRepo{Incident: casefiletest.MakeTestIncident(), Entities: casefiletest.MakeTestEntities(), Timeline: casefiletest.MakeTestTimeline()}
	reports := &safeReportRepo{}
	plans := &countingPlans{}
	svc := &lateAIService{mockAIService: newMockAIService(`{}`), entered: make(chan struct{}), release: make(chan struct{})}
	e := NewEnricher(casefile.Sources{IncidentRepo: repo, ReportRepo: reports}, svc)
	e.SetPlanSink(plans)
	if !e.TriggerAnalysis(AnalysisRequest{IncidentID: "inc-test-001", Trigger: aiops.TriggerAutoEscalation}) {
		t.Fatal("没开始")
	}
	<-svc.entered
	close(svc.release)
	waitAnalysisDone(t, e, "inc-test-001")
	if n, p := reports.count(), plans.count(); n != 1 || p != 1 {
		t.Errorf("正常结束：存了 %d 份报告、交了 %d 次建议", n, p)
	}
}

// 停止取消进行中的深度分析（合作的模型随之返回）：Stop 返回时它已结束，不记「没有完成」（重启后按没做的再定）
func TestEnricher_StopCancelsAnalysisWithoutFailureRecord(t *testing.T) {
	repo := &stopTimelineRepo{MockIncidentRepo: casefiletest.MockIncidentRepo{Incident: casefiletest.MakeTestIncident(), Entities: casefiletest.MakeTestEntities(), Timeline: casefiletest.MakeTestTimeline()}}
	svc := &cancelAIService{mockAIService: newMockAIService(`{}`), entered: make(chan struct{})}
	e := NewEnricher(casefile.Sources{IncidentRepo: repo, ReportRepo: &safeReportRepo{}}, svc)
	if !e.TriggerAnalysis(AnalysisRequest{IncidentID: "inc-test-001", Trigger: aiops.TriggerManual}) {
		t.Fatal("没开始")
	}
	<-svc.entered
	e.Stop()
	if job, ok := e.AnalysisStatus("inc-test-001"); !ok || job.State == JobRunning {
		t.Errorf("Stop 返回时深度分析应已结束：%+v", job)
	}
	if n := repo.added.Load(); n != 0 {
		t.Errorf("停机打断的不记没有完成：%d 条", n)
	}
}

// blockingSummaryAI 摘要：第一次调用报到并等到上下文结束（合作），其余照常
type blockingSummaryAI struct {
	*mockAIService
	entered chan struct{}
	calls   atomic.Int64
}

func (s *blockingSummaryAI) Complete(ctx context.Context, req *ai.CompleteRequest) (*ai.CompleteResult, error) {
	if s.calls.Add(1) == 1 {
		close(s.entered)
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return s.mockAIService.Complete(ctx, req)
}

// 一个摘要正在调模型、其余排满队列时停止：Stop 返回时排着与进行中的都已结束（没开始的不再调模型），不记「没有完成」
func TestEnricher_StopSettlesQueuedSummaries(t *testing.T) {
	repo := &stopTimelineRepo{MockIncidentRepo: casefiletest.MockIncidentRepo{Incident: casefiletest.MakeTestIncident(), Entities: casefiletest.MakeTestEntities(), Timeline: casefiletest.MakeTestTimeline()}}
	svc := &blockingSummaryAI{mockAIService: newMockAIService(throttleSummary), entered: make(chan struct{})}
	e := NewEnricher(casefile.Sources{IncidentRepo: repo, ReportRepo: &safeReportRepo{}}, svc)
	e.EnableBackgroundTrigger(nil, time.UTC)
	bt := e.bgTrigger
	for i := 0; i <= summaryQueueSize; i++ {
		evt := triggerEvent{IncidentID: "inc-test-001", Severity: "high", Trigger: aiops.TriggerIncidentCreated}
		if i == 0 {
			if _, queued := bt.enqueueSummary(evt); !queued {
				t.Fatal("第一个摘要没排上")
			}
			<-svc.entered
			continue
		}
		bt.enqueueSummary(evt)
	}
	e.Stop()
	settled := make(chan struct{})
	go func() {
		bt.waitSummaries()
		close(settled)
	}()
	select {
	case <-settled:
	case <-time.After(2 * time.Second):
		t.Fatal("Stop 返回时还有摘要没结束")
	}
	if n := svc.calls.Load(); n != 1 {
		t.Errorf("停止后排着的摘要不再调模型：调了 %d 次", n)
	}
	if n := repo.added.Load(); n != 0 {
		t.Errorf("停机打断的摘要不记没有完成：%d 条", n)
	}
}

func (r *safeReportRepo) CreateIfIncident(ctx context.Context, rep *database.AIReport, _ database.IncidentMark) (bool, error) {
	return true, r.Create(ctx, rep)
}
