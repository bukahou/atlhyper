package investigation

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// 手动要摘要：同一轮里照旧用现成的（写明按几点的），又开始了新的一轮就重新做；内存里缓存的那一份同样按轮认
func TestSummarize_RedoneForNewRound(t *testing.T) {
	f := newCurrencyFixture(t)
	ctx := context.Background()
	svc := newMockAIService(throttleSummary)
	e := NewEnricher(casefile.Sources{IncidentRepo: f.db.AIOpsIncident, ReportRepo: f.db.AIReport}, svc)
	e.cooldown = 0
	summarize := func() *SummarizeResponse {
		t.Helper()
		out, err := e.Summarize(ctx, f.id)
		if err != nil {
			t.Fatal(err)
		}
		if out.AsOf == "" {
			t.Error("要写明按几点的情况")
		}
		return out
	}

	now := time.Now().UTC()
	f.recover(now.Add(-time.Minute))
	summarize() // 恢复观察中：报告存下，内存里也缓存
	if again := summarize(); !again.FromCache || svc.callCount.Load() != 1 {
		t.Fatalf("同一轮用现成的：%v 调了 %d 次", again.FromCache, svc.callCount.Load())
	}
	f.recur(now.Add(5 * time.Minute)) // 同一轮里又出问题
	if again := summarize(); !again.FromCache || svc.callCount.Load() != 1 {
		t.Fatalf("同一轮里反复仍用现成的：%v 调了 %d 次", again.FromCache, svc.callCount.Load())
	}
	f.recover(now.Add(10 * time.Minute))
	f.recur(now.Add(3 * time.Hour))
	if fresh := summarize(); fresh.FromCache || svc.callCount.Load() != 2 {
		t.Fatalf("新的一轮要重新做：%v 调了 %d 次", fresh.FromCache, svc.callCount.Load())
	}
}

// 新的一轮开始后自动做的摘要也不拿上一轮缓存的
func TestSummarizeBackground_CacheIsPerRound(t *testing.T) {
	f := newCurrencyFixture(t)
	svc := newMockAIService(throttleSummary)
	e := NewEnricher(casefile.Sources{IncidentRepo: f.db.AIOpsIncident, ReportRepo: f.db.AIReport}, svc)
	e.cooldown = 0
	now := time.Now().UTC()
	f.recover(now.Add(-time.Minute))
	for range 2 {
		if _, err := e.SummarizeBackground(context.Background(), f.id, aiops.TriggerIncidentCreated); err != nil {
			t.Fatal(err)
		}
	}
	if n := svc.callCount.Load(); n != 1 {
		t.Fatalf("同一轮用缓存：调了 %d 次", n)
	}
	f.recur(now.Add(3 * time.Hour))
	if _, err := e.SummarizeBackground(context.Background(), f.id, aiops.TriggerStateEscalated); err != nil {
		t.Fatal(err)
	}
	if n := svc.callCount.Load(); n != 2 {
		t.Errorf("新的一轮要重新做：调了 %d 次", n)
	}
}

type unreadReports struct{ database.AIReportRepository }

func (unreadReports) ListByIncident(context.Context, string) ([]*database.AIReport, error) {
	return nil, errors.New("库忙")
}

// 已有的摘要没读到：报错，不当成没有去调模型
func TestSummarize_ReportsUnread(t *testing.T) {
	f := newCurrencyFixture(t)
	svc := newMockAIService(throttleSummary)
	if _, err := NewEnricher(casefile.Sources{IncidentRepo: f.db.AIOpsIncident, ReportRepo: unreadReports{f.db.AIReport}}, svc).Summarize(context.Background(), f.id); err == nil || svc.callCount.Load() != 0 {
		t.Errorf("没读到要报错、不调模型：%v 调了 %d 次", err, svc.callCount.Load())
	}
}
