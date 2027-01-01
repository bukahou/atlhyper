package investigation

import (
	"context"
	"slices"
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

// scriptedRuns 深度分析：放一次行才交一次报告；交完、存下之前先跑 after（模拟查的时候事件变了）
type scriptedRuns struct {
	*gatedAI
	after func(run int32)
}

func (s *scriptedRuns) Analyze(ctx context.Context, req *ai.AnalyzeRequest) (*ai.AnalyzeResult, error) {
	run := s.total.Add(1)
	s.now.Add(1)
	defer s.now.Add(-1)
	select {
	case <-s.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if _, err := req.Finish.Call(ctx, req.ClusterID, casefiletest.AllowAll, []byte(reporttest.GoodReport)); err != nil {
		return nil, err
	}
	if s.after != nil {
		s.after(run)
	}
	return &ai.AnalyzeResult{End: ai.EndSubmitted, Finished: true, ProviderName: "p", Model: "m"}, nil
}

// 沿用上一份结论 × 查的时候事件变了 × 排队的自动调查，串成一条路：
// 第一次查的时候恢复了（不给方案）→ 同一轮里又出问题、更严重：先按那份补建待批准的方案，另排一次自动调查 → 排队期间不当成已经查过 →
// 轮到时确实有新的理由（严重度升高），照查，新的结论把补建的方案换掉 → 再升级一次、没有新证据：沿用刚才那份，不再查
func TestFlow_RecoveredConclusionQueuedAndReused(t *testing.T) {
	ctx := context.Background()
	f := newCurrencyFixture(t)
	casefiletest.CreateBudgetIncident(t, f.db, "inc-busy")
	putBudget(t, f.db, &database.AIRoleBudget{Role: "background", AutoTriggerMinSeverity: "off"})
	putBudget(t, f.db, analysisAuto("medium", "auto"))
	began := time.Now().UTC()
	svc := &scriptedRuns{gatedAI: &gatedAI{mockAIService: newMockAIService(""), release: make(chan struct{}, 8)}}
	svc.after = func(run int32) {
		if run == 1 {
			f.recover(began.Add(time.Second))
		}
	}
	e := NewEnricher(casefile.Sources{IncidentRepo: f.db.AIOpsIncident, ReportRepo: f.db.AIReport}, svc)
	t.Cleanup(e.Stop)
	e.SetPlanSink(f.plans)
	e.SetChanges(&fakeChanges{})
	e.SetMaxAutoInvestigations(1)
	bt := budgetTrigger(e, f.db)
	bt.queue = make(chan triggerEvent, 8)
	e.bgTrigger = bt
	drain := func() {
		for len(bt.queue) > 0 {
			bt.processSync(<-bt.queue)
		}
	}
	send := func(kind aiops.TransitionKind, id, sev string, recurrence int) {
		e.OnIncidentTransition(aiops.IncidentTransition{IncidentID: id, Kind: kind, Severity: sev, Recurrence: recurrence, At: time.Now().UTC()})
		drain()
	}
	reports := func() []*database.AIReport {
		t.Helper()
		rows, err := f.db.AIReport.ListByIncident(ctx, f.id)
		f.must(err)
		return rows
	}

	send(aiops.TransitionCreated, f.id, "high", 0)
	svc.release <- struct{}{}
	eventually(t, "第一份存下", func() bool { return len(reports()) == 1 })
	first := reports()[0]
	if first.Outdated != model.ReportOutdatedRecovered || len(f.plans.proposed) != 0 {
		t.Fatalf("前提：查的时候恢复了，不给方案：%q %v", first.Outdated, f.plans.proposed)
	}

	eventually(t, "第一次结束", func() bool { return svc.now.Load() == 0 })
	send(aiops.TransitionCreated, "inc-busy", "high", 0) // 占住唯一的名额
	eventually(t, "别的一起在查", func() bool { return svc.now.Load() == 1 })
	f.recur(began.Add(5 * time.Minute))
	send(aiops.TransitionRecurred, f.id, "critical", 1)
	send(aiops.TransitionEscalated, f.id, "critical", 1)
	if !slices.Equal(f.plans.forApproval, []int64{first.ID}) {
		t.Fatalf("又出问题先补建待批准的方案：%v", f.plans.forApproval)
	}
	if job, _ := e.AnalysisStatus(f.id); job.QueuedBehind != 1 {
		t.Fatalf("更严重了：另排一次：%+v", job)
	}

	svc.release <- struct{}{}
	eventually(t, "轮到这一起", func() bool { return svc.total.Load() == 3 })
	svc.release <- struct{}{}
	eventually(t, "第二份存下", func() bool { return len(reports()) == 2 })
	eventually(t, "第二次结束", func() bool { _, busy := e.AnalysisStatus(f.id); return busy && svc.now.Load() == 0 })
	second := reports()[0]
	eventually(t, "新结论建方案", func() bool { job, _ := e.AnalysisStatus(f.id); return job.State == JobSucceeded })
	if second.Outdated != "" || !slices.Contains(f.plans.proposed, second.ID) || len(f.plans.superseded) != 3 { // 补建时、别的一起、这一次各作废一次
		t.Errorf("新的结论替掉补建的：%q 新建 %v 作废 %v", second.Outdated, f.plans.proposed, f.plans.superseded)
	}

	bt.now = func() time.Time { return time.Now().Add(autoDedupWindow + time.Minute) } // 过了「刚查过」的窗口
	send(aiops.TransitionEscalated, f.id, "critical", 0)
	if n := svc.total.Load(); n != 3 {
		t.Errorf("没有新证据，沿用刚才那份：一共调了 %d 次", n)
	}
}
