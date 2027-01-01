package investigation

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// regroupSetup 代表 inc-1 已有一份深度分析的结论；组员 inc-2 随后加入
func regroupSetup(t *testing.T, analysisMode string) (*database.DB, *Enricher) {
	t.Helper()
	db := casefiletest.OpenResumeDB(t)
	at := time.Now().UTC().Add(-20 * time.Minute).Truncate(time.Second)
	for _, inc := range []*database.AIOpsIncident{casefiletest.CrashIncident("inc-1", "cache-0", "", at), casefiletest.CrashIncident("inc-2", "cache-1", "", at.Add(8*time.Minute))} {
		if err := db.AIOpsIncident.CreateIncident(context.Background(), inc); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.AIOpsIncident.SetCoGroup(context.Background(), "inc-1", []string{"inc-1", "inc-2"}); err != nil {
		t.Fatal(err)
	}
	if err := db.AIReport.Create(context.Background(), &database.AIReport{IncidentID: "inc-1", ClusterID: "cluster-1", Role: "analysis", Trigger: aiops.TriggerAutoEscalation,
		Summary: "s", CreatedAt: at.Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	putBudget(t, db, &database.AIRoleBudget{Role: "analysis", AutoTriggerMinSeverity: "medium", AutoTriggerMode: analysisMode})
	e := NewEnricher(casefile.Sources{IncidentRepo: db.AIOpsIncident, ReportRepo: db.AIReport}, failingAnalyzeService{mockAIService: newMockAIService(`{}`), err: errors.New("桩：深度分析不真的跑")})
	e.bgTrigger = budgetTrigger(e, db)
	return db, e
}

// 组员加入、代表已有结论：给代表自动重查一次（自动、没有发起人）；同一组第二次不再自动重查；重启时放回的组员不触发
func TestRegroup_RepresentativeReinvestigatedOnce(t *testing.T) {
	_, e := regroupSetup(t, "auto")
	e.OnCoGroupMember(aiops.IncidentCoGroupMember{ClusterID: "cluster-1", IncidentID: "inc-2", GroupID: "inc-1", Restored: true})
	time.Sleep(50 * time.Millisecond)
	if _, started := e.AnalysisStatus("inc-1"); started {
		t.Fatal("重启时放回的组员不触发重查")
	}

	e.reinvestigateOnRegroup("inc-1")
	job, started := e.AnalysisStatus("inc-1")
	if !started || job.RequestedBy != "" {
		t.Fatalf("代表自动重查一次：%v %+v", started, job)
	}
	waitAnalysisDone(t, e, "inc-1")
	e.jobs = newAnalysisJobs(time.Now) // 清掉内存里这一次的状态，只看第二次有没有被带出

	e.reinvestigateOnRegroup("inc-1")
	if _, started := e.AnalysisStatus("inc-1"); started {
		t.Error("每组最多自动重查一次")
	}
}

// 深度分析设成手动：按原规则不自动重查（结论上会写可能过时）
func TestRegroup_BlockedByRules(t *testing.T) {
	_, e := regroupSetup(t, "manual")
	e.reinvestigateOnRegroup("inc-1")
	if _, started := e.AnalysisStatus("inc-1"); started {
		t.Error("深度分析是手动模式：不自动重查")
	}
}

// 自动重查没做成（失败）的那一次，重启后也算这一组用过（失败记录在时间线里，带触发 auto_regroup）
func TestRegroup_FailedRunCountsAfterRestart(t *testing.T) {
	db, e := regroupSetup(t, "auto")
	e.reinvestigateOnRegroup("inc-1")
	if _, started := e.AnalysisStatus("inc-1"); !started {
		t.Fatal("阳性对照：第一次要自动重查")
	}
	waitAnalysisDone(t, e, "inc-1")

	restarted := NewEnricher(casefile.Sources{IncidentRepo: db.AIOpsIncident, ReportRepo: db.AIReport}, failingAnalyzeService{mockAIService: newMockAIService(`{}`), err: errors.New("桩")})
	restarted.bgTrigger = budgetTrigger(restarted, db)
	restarted.reinvestigateOnRegroup("inc-1")
	if _, started := restarted.AnalysisStatus("inc-1"); started {
		t.Error("失败的那一次重启后也算用过：不再自动重查")
	}
}
