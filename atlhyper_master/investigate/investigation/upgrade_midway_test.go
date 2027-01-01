package investigation

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
)

// 上一个发布版的表结构（第 84 版起是后来的）
const releasedSchema = 83

// 深度分析跑到一半升级：旧版没存报告、也没记「没有完成」。升级后接着定、重新查一次，报告带上按几点的情况查的，方案照建；
// 旧版存下的报告（没有取证据的时刻）照样读得出，复发限次照样按它算
func TestUpgrade_AnalysisInterrupted(t *testing.T) {
	ctx := context.Background()
	old := casefiletest.OpenResumeDB(t)
	casefiletest.CreateBudgetIncident(t, old, "inc-half") // 一分钟前开立，自动调查正在查
	casefiletest.CreateBudgetIncident(t, old, "inc-done") // 旧版已经查完
	putBudget(t, old, &database.AIRoleBudget{Role: "background", AutoTriggerMinSeverity: "off"})
	putBudget(t, old, analysisAuto("medium", "auto"))
	written := time.Now().UTC().Add(-30 * time.Second).Truncate(time.Second)
	if err := old.AIReport.Create(ctx, &database.AIReport{IncidentID: "inc-done", ClusterID: "cluster-1", Role: aiops.InvestigationRoleAnalysis, Trigger: aiops.TriggerIncidentCreated,
		Findings: earlierFindings, DurationMs: 20_000, IncidentSeverity: "high", IncidentMembers: 1, CreatedAt: written}); err != nil {
		t.Fatal(err)
	}

	db := sqlitetest.UpgradeFrom(t, old, releasedSchema, nil)
	repo.Init(db, sqlite.NewDialect())
	svc, plans := &dedupAI{mockAIService: newMockAIService(throttleSummary)}, &recordingPlanSink{}
	e := NewEnricher(casefile.Sources{IncidentRepo: db.AIOpsIncident, ReportRepo: db.AIReport}, svc)
	e.SetPlanSink(plans)
	bt := budgetTrigger(e, db)
	bt.queue = make(chan triggerEvent, 8)
	e.bgTrigger = bt
	e.ResumeAutoInvestigations(ctx)
	for len(bt.queue) > 0 {
		bt.processSync(<-bt.queue)
	}
	waitAnalysisDone(t, e, "inc-half")
	if n := svc.analyses.Load(); n != 1 {
		t.Fatalf("只有查到一半的那起重新查：%d 次", n)
	}
	rows, err := db.AIReport.ListByIncident(ctx, "inc-half")
	if err != nil || len(rows) != 1 || rows[0].EvidenceAt.IsZero() || rows[0].Outdated != "" || len(plans.proposed) != 1 {
		t.Errorf("重新查的那份：%+v %v，方案 %v", rows, err, plans.proposed)
	}
	rows, err = db.AIReport.ListByIncident(ctx, "inc-done")
	if err != nil || len(rows) != 1 || !rows[0].EvidenceAt.IsZero() || rows[0].Outdated != "" || !rows[0].AsOf().Equal(written.Add(-20*time.Second)) {
		t.Fatalf("旧报告按写完的时刻减用时算：%+v %v", rows, err)
	}
	if reason, _ := recurrenceSkip(time.Now(), autoRunsOf(rows), "high", 1); reason != aiops.InvestigationSkipInterval {
		t.Errorf("旧报告照样算一次自动调查：%q", reason)
	}
}

// 自动调查同时查的起数有上限，后面的可能排上很久：排着的时候主控重启，开立得早、还在出问题的也接着定；
// 已经恢复的、开立太久的不再为它查
func TestResume_QueuedForLongStillInvestigated(t *testing.T) {
	ctx := context.Background()
	db := casefiletest.OpenResumeDB(t)
	now := time.Now().UTC().Truncate(time.Second)
	for id, x := range map[string]struct {
		ago   time.Duration
		state string
	}{
		"inc-queued":    {40 * time.Minute, string(aiops.StateIncident)},
		"inc-recovered": {40 * time.Minute, string(aiops.StateRecovery)},
		"inc-old":       {3 * time.Hour, string(aiops.StateIncident)},
	} {
		at := now.Add(-x.ago)
		if err := db.AIOpsIncident.CreateIncident(ctx, &database.AIOpsIncident{ID: id, ClusterID: "cluster-1", State: x.state, Severity: "high",
			Subject: "shop/deployment/" + id, Source: database.IncidentSourceCondition, ConditionID: "cond-" + id, StartedAt: at, CreatedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	putBudget(t, db, &database.AIRoleBudget{Role: "background", AutoTriggerMinSeverity: "off"})
	putBudget(t, db, analysisAuto("medium", "auto"))
	svc := &dedupAI{mockAIService: newMockAIService(throttleSummary)}
	e := NewEnricher(casefile.Sources{IncidentRepo: db.AIOpsIncident, ReportRepo: db.AIReport}, svc)
	bt := budgetTrigger(e, db)
	bt.queue = make(chan triggerEvent, 8)
	e.bgTrigger = bt
	e.ResumeAutoInvestigations(ctx)
	for len(bt.queue) > 0 {
		bt.processSync(<-bt.queue)
	}
	if _, ok := e.AnalysisStatus("inc-queued"); !ok {
		t.Fatal("排着队时重启，还在出问题的要接着定")
	}
	waitAnalysisDone(t, e, "inc-queued")
	if n := svc.analyses.Load(); n != 1 {
		t.Errorf("已恢复的、开立太久的不查：%d 次", n)
	}
}
