package investigation

import (
	"context"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// 查的几分钟里事件恢复了（报告标明、没给方案），之后又出问题：同一轮里的，那份结论又对得上了 ⇒ 按它补建方案、不再标，更早报告的
// 待批准方案作废；不花钱重查。又开始了新的一轮、还在恢复、已经有更新的结论的不动
func TestWithheldAdvice_RestoredWhenSameRoundRecurs(t *testing.T) {
	soon := time.Now().UTC().Add(time.Minute)
	for name, c := range map[string]struct {
		after    func(f *currencyFixture)
		outdated string
		restored bool
	}{
		"同一轮里又出问题": {func(f *currencyFixture) { f.recur(soon.Add(5 * time.Minute)) }, "", true},
		"又开始了新的一轮": {func(f *currencyFixture) { f.recur(soon.Add(2 * time.Hour)) }, model.ReportOutdatedRecovered, false},
		"还在恢复观察":   {func(*currencyFixture) {}, model.ReportOutdatedRecovered, false},
		"有更新的结论": {func(f *currencyFixture) {
			f.recur(soon.Add(5 * time.Minute))
			f.must(f.db.AIReport.Create(context.Background(), &database.AIReport{IncidentID: f.id, ClusterID: "cluster-1", Role: "analysis", Trigger: aiops.TriggerManual, CreatedAt: soon.Add(10 * time.Minute)}))
		}, model.ReportOutdatedRecovered, false},
	} {
		t.Run(name, func(t *testing.T) {
			f := newCurrencyFixture(t)
			svc := &changingAI{mockAIService: newMockAIService(""), after: func() { f.recover(soon) }}
			e := NewEnricher(casefile.Sources{IncidentRepo: f.db.AIOpsIncident, ReportRepo: f.db.AIReport}, svc)
			e.SetPlanSink(f.plans)
			e.bgTrigger = budgetTrigger(e, f.db)
			f.must(e.runAnalysis(context.Background(), AnalysisRequest{IncidentID: f.id, Trigger: aiops.TriggerIncidentCreated}))
			rows, _ := f.db.AIReport.ListByIncident(context.Background(), f.id)
			if len(rows) != 1 || rows[0].Outdated != model.ReportOutdatedRecovered || len(f.plans.proposed) != 0 {
				t.Fatalf("前提：查的时候恢复了，标明、不建方案：%+v %v", rows, f.plans.proposed)
			}
			id := rows[0].ID

			c.after(f)
			for range 2 { // 同一次变化处理两遍（重启后再看一次）只补一次
				e.bgTrigger.processSync(triggerEvent{IncidentID: f.id, recurred: true})
			}
			got, _ := f.db.AIReport.GetByID(context.Background(), id)
			if got.Outdated != c.outdated {
				t.Errorf("标记应为 %q：%q", c.outdated, got.Outdated)
			}
			want := []int64{}
			if c.restored {
				want = []int64{id}
			}
			if !slices.Equal(f.plans.forApproval, want) || len(f.plans.proposed) != 0 || len(f.plans.superseded) != len(want) {
				t.Errorf("补建的只待批准：%v（自动那条路 %v），作废更早的 %v", f.plans.forApproval, f.plans.proposed, f.plans.superseded)
			}
		})
	}
}

// 整条路：引擎发来「又出问题」与紧接着的「升级」，那次升级因 6 小时内查过而不重查；方案照样有
func TestWithheldAdvice_RecurrenceThenIntervalSkip(t *testing.T) {
	f := newCurrencyFixture(t)
	now := time.Now().UTC()
	svc := &changingAI{mockAIService: newMockAIService(""), after: func() { f.recover(now.Add(time.Second)) }}
	e := NewEnricher(casefile.Sources{IncidentRepo: f.db.AIOpsIncident, ReportRepo: f.db.AIReport}, svc)
	e.SetPlanSink(f.plans)
	e.bgTrigger = budgetTrigger(e, f.db)
	e.bgTrigger.queue = make(chan triggerEvent, 4)
	putBudget(t, f.db, &database.AIRoleBudget{Role: "background", AutoTriggerMinSeverity: "off"})
	putBudget(t, f.db, analysisAuto("medium", "auto"))
	f.must(e.runAnalysis(context.Background(), AnalysisRequest{IncidentID: f.id, Trigger: aiops.TriggerIncidentCreated}))

	f.recur(now.Add(5 * time.Minute))
	for _, kind := range []aiops.TransitionKind{aiops.TransitionRecurred, aiops.TransitionEscalated} {
		e.OnIncidentTransition(aiops.IncidentTransition{IncidentID: f.id, Kind: kind, Severity: "high", Recurrence: 1, At: now.Add(5 * time.Minute)})
	}
	for len(e.bgTrigger.queue) > 0 {
		e.bgTrigger.processSync(<-e.bgTrigger.queue)
	}
	if len(f.plans.forApproval) != 1 {
		t.Errorf("没有重查，也没有补建方案：%v", f.plans.forApproval)
	}
	if rows, _ := f.db.AIReport.ListByIncident(context.Background(), f.id); len(rows) != 1 {
		t.Errorf("不该为此重查：%d 份报告", len(rows))
	}
}

// 又出问题与补建之间主控重启了：启动时按库里的样子补上
func TestWithheldAdvice_RestoredAfterRestart(t *testing.T) {
	f := newCurrencyFixture(t)
	now := time.Now().UTC()
	svc := &changingAI{mockAIService: newMockAIService(""), after: func() { f.recover(now.Add(time.Second)) }}
	f.investigate(svc, f.db.AIReport)
	f.recur(now.Add(5 * time.Minute))

	e := NewEnricher(casefile.Sources{IncidentRepo: f.db.AIOpsIncident, ReportRepo: f.db.AIReport}, svc)
	e.SetPlanSink(f.plans)
	e.bgTrigger = budgetTrigger(e, f.db)
	e.bgTrigger.queue = make(chan triggerEvent, 4)
	e.ResumeAutoInvestigations(context.Background())
	if len(f.plans.forApproval) != 1 {
		t.Errorf("启动时应补建：%v", f.plans.forApproval)
	}
}
