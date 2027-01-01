package investigation

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/investigation/report/reporttest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

type captureReportRepo struct {
	database.AIReportRepository
	saved []*database.AIReport
}

func (c *captureReportRepo) ListByIncident(context.Context, string) ([]*database.AIReport, error) {
	return nil, nil
}

func (c *captureReportRepo) Create(_ context.Context, r *database.AIReport) error {
	c.saved = append(c.saved, r)
	return nil
}

// durationAIService 在 mockAIService 基础上让 Complete / Analyze 带回耗时
type durationAIService struct {
	*mockAIService
}

func (d *durationAIService) Complete(ctx context.Context, req *ai.CompleteRequest) (*ai.CompleteResult, error) {
	r, err := d.mockAIService.Complete(ctx, req)
	if r != nil {
		r.Duration = 1500 * time.Millisecond
	}
	return r, err
}

// Analyze 像真的模型一样用交报告的工具交一份
func (d *durationAIService) Analyze(ctx context.Context, req *ai.AnalyzeRequest) (*ai.AnalyzeResult, error) {
	if _, err := req.Finish.Call(ctx, req.ClusterID, allowAll, []byte(reporttest.GoodReport)); err != nil {
		return nil, err
	}
	return &ai.AnalyzeResult{End: ai.EndSubmitted, Finished: true, ProviderName: "p", Model: "m", Duration: 11 * time.Second}, nil
}

// A6：报告耗时曾恒为 0.0s（保存报告时没写 DurationMs）
func TestReports_RecordLLMDuration(t *testing.T) {
	repo := &mockIncidentRepo{incident: makeTestIncident(), entities: makeTestEntities(), timeline: makeTestTimeline()}
	reports := &captureReportRepo{}
	svc := &durationAIService{newMockAIService(throttleSummary)}
	e := NewEnricher(repo, reports, svc)

	if _, err := e.SummarizeBackground(context.Background(), "inc-test-001", "manual"); err != nil {
		t.Fatal(err)
	}
	if err := e.runAnalysis(context.Background(), AnalysisRequest{IncidentID: "inc-test-001", Trigger: aiops.TriggerManual}); err != nil {
		t.Fatal(err)
	}
	if len(reports.saved) != 2 {
		t.Fatalf("应保存 2 份报告，得到 %d", len(reports.saved))
	}
	got := map[string]int64{}
	for _, r := range reports.saved {
		got[r.Role] = r.DurationMs
	}
	if got["background"] != 1500 || got["analysis"] != 11000 {
		t.Errorf("耗时未写入报告：%v", got)
	}
}

// 自动触发的深度分析曾被标成「手动触发」（TriggerAnalysis 写死了 "manual"）
func TestTriggerAnalysis_RecordsTriggerSource(t *testing.T) {
	for _, trigger := range []string{aiops.TriggerManual, aiops.TriggerAutoEscalation} {
		repo := &mockIncidentRepo{incident: makeTestIncident(), entities: makeTestEntities(), timeline: makeTestTimeline()}
		reports := &captureReportRepo{}
		e := NewEnricher(repo, reports, &durationAIService{newMockAIService(`{}`)})

		if !e.TriggerAnalysis(AnalysisRequest{IncidentID: "inc-test-001", Trigger: trigger}) {
			t.Fatal("应启动")
		}
		deadline := time.Now().Add(2 * time.Second)
		for {
			if st, _ := e.AnalysisStatus("inc-test-001"); st.State != JobRunning {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("分析未结束")
			}
			time.Sleep(5 * time.Millisecond)
		}
		if len(reports.saved) != 1 || reports.saved[0].Trigger != trigger {
			t.Errorf("trigger = %+v，want %s", reports.saved, trigger)
		}
	}
}

func (c *captureReportRepo) CreateIfIncident(ctx context.Context, rep *database.AIReport, _ database.IncidentMark) (bool, error) {
	return true, c.Create(ctx, rep)
}
