package investigation

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// raisedSetup 一起事件、后台额度用完（不做摘要）、深度分析门槛 high、自动；返回深度分析记成哪些触发
func raisedSetup(t *testing.T, id string) (*database.DB, *Enricher, *backgroundTrigger) {
	t.Helper()
	db := casefiletest.OpenResumeDB(t)
	casefiletest.CreateBudgetIncident(t, db, id)
	putBudget(t, db, &database.AIRoleBudget{Role: "background", AutoTriggerMinSeverity: "medium"})
	putBudget(t, db, analysisAuto("high", "auto"))
	svc, _ := routedAI(t, db)
	e := NewEnricher(casefile.Sources{IncidentRepo: db.AIOpsIncident, ReportRepo: db.AIReport}, svc)
	return db, e, budgetTrigger(e, db)
}

// skipDetailsOf 时间线里「没有自动调查」的各条（不分原因）
func skipDetailsOf(t *testing.T, db *database.DB, id string) []aiops.InvestigationSkip {
	t.Helper()
	rows, err := db.AIOpsIncident.GetTimeline(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	var out []aiops.InvestigationSkip
	for _, row := range rows {
		if row.EventType != aiops.TimelineInvestigationSkipped {
			continue
		}
		var d aiops.InvestigationSkip
		if err := json.Unmarshal([]byte(row.Detail), &d); err != nil {
			t.Fatal(err)
		}
		out = append(out, d)
	}
	return out
}

func analysisTriggers(t *testing.T, db *database.DB, id string) []string {
	t.Helper()
	var out []string
	for _, f := range analysisFailuresOf(t, db, id) {
		out = append(out, f.Trigger)
	}
	return out
}

// 开立时没到深度分析的门槛（medium），之后升档第一次够到（→ high）：自动做一次深度分析（记成 severity_raised，不另做摘要）；
// 同一次再提交被去重挡住
func TestSeverityRaised_FirstReachTriggersAnalysis(t *testing.T) {
	db, e, bt := raisedSetup(t, "inc-s")
	evt := triggerEvent{IncidentID: "inc-s", Severity: "high", FromSeverity: "medium", Trigger: aiops.TriggerSeverityRaised}
	bt.processSync(evt)
	if _, ok := e.AnalysisStatus("inc-s"); !ok {
		t.Fatal("升档第一次够到门槛应自动做深度分析")
	}
	waitAnalysisDone(t, e, "inc-s")
	bt.processSync(evt)
	waitAnalysisDone(t, e, "inc-s")
	if got := analysisTriggers(t, db, "inc-s"); len(got) != 1 || got[0] != aiops.TriggerSeverityRaised {
		t.Fatalf("深度分析一次、记成 severity_raised：%v", got)
	}
	reports, _ := db.AIReport.ListByIncident(context.Background(), "inc-s")
	for _, r := range reports {
		if r.Role == "background" {
			t.Errorf("升档的触发不另做摘要：%+v", r)
		}
	}
}

// 对照：开立时已经够到门槛的（升档前就是 high）不多触发一次；升档了仍没到门槛的不触发
func TestSeverityRaised_NotFirstReachNoTrigger(t *testing.T) {
	for _, c := range []struct{ name, from, to string }{
		{"升档前已到门槛", "high", "critical"},
		{"升档后仍没到", "low", "medium"},
	} {
		t.Run(c.name, func(t *testing.T) {
			db, e, bt := raisedSetup(t, "inc-n")
			bt.processSync(triggerEvent{IncidentID: "inc-n", Severity: c.to, FromSeverity: c.from, Trigger: aiops.TriggerSeverityRaised})
			if _, ok := e.AnalysisStatus("inc-n"); ok {
				t.Fatal("不应自动做深度分析")
			}
			if n := routeCallsTotal(); n != 0 {
				t.Errorf("不调模型（调了 %d 次）", n)
			}
			if rows, _ := db.AIOpsIncident.GetTimeline(context.Background(), "inc-n"); len(rows) != 0 {
				t.Errorf("不是这种触发，不在时间线上留痕：%d 条", len(rows))
			}
		})
	}
}

// 每天上限照样挡得住：同一对象同一条检测 24 小时内已自动调查够次数，不查，时间线记一条
func TestSeverityRaised_DailyCapStillApplies(t *testing.T) {
	db, e, bt := raisedSetup(t, "inc-c")
	now := time.Now().UTC()
	for i := range model.AutoInvestigationsPerDay {
		if err := db.AIReport.Create(context.Background(), &database.AIReport{IncidentID: "inc-c", ClusterID: "cluster-1", Role: "background",
			Trigger: aiops.TriggerStateEscalated, IncidentSeverity: "medium", CreatedAt: now.Add(-time.Duration(i+1) * time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	bt.processSync(triggerEvent{IncidentID: "inc-c", Severity: "high", FromSeverity: "medium", Trigger: aiops.TriggerSeverityRaised})
	if _, ok := e.AnalysisStatus("inc-c"); ok {
		t.Fatal("每天上限到了，不应自动做深度分析")
	}
	skips := skipDetailsOf(t, db, "inc-c")
	if len(skips) != 1 || skips[0].Reason != aiops.InvestigationSkipDailyCap {
		t.Errorf("时间线记一条每天上限：%+v", skips)
	}
}

// 复发限次照样挡得住：复发过的事件，上次自动调查时已是 high、还在间隔内，不重查
func TestSeverityRaised_RecurrenceGateStillApplies(t *testing.T) {
	db, e, bt := raisedSetup(t, "inc-r")
	if err := db.AIReport.Create(context.Background(), &database.AIReport{IncidentID: "inc-r", ClusterID: "cluster-1", Role: "analysis",
		Trigger: aiops.TriggerIncidentCreated, IncidentSeverity: "high", CreatedAt: time.Now().Add(-10 * time.Minute)}); err != nil {
		t.Fatal(err)
	}
	bt.processSync(triggerEvent{IncidentID: "inc-r", Severity: "high", FromSeverity: "medium", Trigger: aiops.TriggerSeverityRaised, Recurrence: 1})
	if _, ok := e.AnalysisStatus("inc-r"); ok {
		t.Fatal("复发后刚自动调查过，不应再查")
	}
	if skips := skipDetailsOf(t, db, "inc-r"); len(skips) != 1 || skips[0].Reason != aiops.InvestigationSkipInterval {
		t.Errorf("时间线记一条间隔内：%+v", skips)
	}
}

// 受影响的事件（归在源头下）不因升档触发：时间线记 linked
func TestSeverityRaised_LinkedMemberSkipped(t *testing.T) {
	db, e, bt := raisedSetup(t, "inc-l")
	e.SetLinks(casefiletest.FakeLinks{Active: map[string]string{"inc-l": "inc-root"}})
	bt.processSync(triggerEvent{IncidentID: "inc-l", Severity: "high", FromSeverity: "medium", Trigger: aiops.TriggerSeverityRaised})
	if _, ok := e.AnalysisStatus("inc-l"); ok {
		t.Fatal("归在源头下的不因升档自动调查")
	}
	if skips := skipDetailsOf(t, db, "inc-l"); len(skips) != 1 || skips[0].Reason != aiops.InvestigationSkipLinked {
		t.Errorf("时间线记 linked：%+v", skips)
	}
}

// 事件变化 → 触发：单独升档、复发时一起升档的都交成 severity_raised（带升档之前的那一档）；复发没升档、关闭等不交。
// 复发另交一条「又出问题」（不是调查触发）
func TestOnIncidentTransition_SeverityRaisedSubmitted(t *testing.T) {
	e := NewEnricher(casefile.Sources{IncidentRepo: &casefiletest.MockIncidentRepo{}}, newMockAIService(""))
	e.bgTrigger = &backgroundTrigger{enricher: e, queue: make(chan triggerEvent, 8)}
	e.OnIncidentTransition(aiops.IncidentTransition{Kind: aiops.TransitionSeverityRaised, IncidentID: "inc-1", Severity: "high", PreviousSeverity: "medium"})
	e.OnIncidentTransition(aiops.IncidentTransition{Kind: aiops.TransitionRecurred, IncidentID: "inc-2", Severity: "high", PreviousSeverity: "low", Recurrence: 2})
	e.OnIncidentTransition(aiops.IncidentTransition{Kind: aiops.TransitionRecurred, IncidentID: "inc-3", Severity: "high", Recurrence: 1})
	e.OnIncidentTransition(aiops.IncidentTransition{Kind: aiops.TransitionClosed, IncidentID: "inc-4", Severity: "high"})
	want := []triggerEvent{
		{IncidentID: "inc-1", Severity: "high", FromSeverity: "medium", Trigger: aiops.TriggerSeverityRaised},
		{IncidentID: "inc-2", recurred: true},
		{IncidentID: "inc-2", Severity: "high", FromSeverity: "low", Trigger: aiops.TriggerSeverityRaised, Recurrence: 2},
		{IncidentID: "inc-3", recurred: true},
	}
	for _, w := range want {
		select {
		case got := <-e.bgTrigger.queue:
			if got != w {
				t.Errorf("交上的触发 = %+v, want %+v", got, w)
			}
		default:
			t.Fatalf("少交了 %+v", w)
		}
	}
	if len(e.bgTrigger.queue) != 0 {
		t.Errorf("多交了：%+v", <-e.bgTrigger.queue)
	}
}
