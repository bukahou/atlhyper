package investigation

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// 主体在名单命名空间里的事件：不自动调查（不调模型），时间线记一条 test_tool；名单外的照常自动调查
func TestBackgroundTrigger_TestToolSubjectSkipped(t *testing.T) {
	now := time.Now().UTC()
	inc := &database.AIOpsIncident{ID: "inc-t", ClusterID: "cluster-1", State: "incident", Severity: "critical", Subject: casefiletest.HiddenNS + "/deployment/tool",
		StartedAt: now, CreatedAt: now}
	repo := &timelineRepo{MockIncidentRepo: casefiletest.MockIncidentRepo{Incident: inc, Entities: casefiletest.MakeTestEntities(), Timeline: casefiletest.MakeTestTimeline()}}
	svc := newMockAIService(throttleSummary)
	e := NewEnricher(casefile.Sources{IncidentRepo: repo, ReportRepo: &casefiletest.ReportsByIncident{}}, svc)
	e.sources.TestTools = casefiletest.HiddenList
	bt := &backgroundTrigger{enricher: e, seen: map[autoDedupKey]time.Time{}}
	bt.processSync(triggerEvent{IncidentID: "inc-t", Severity: "critical", Trigger: aiops.TriggerIncidentCreated})
	bt.processSync(triggerEvent{IncidentID: "inc-t", Severity: "critical", Trigger: aiops.TriggerStateEscalated})
	if svc.callCount.Load() != 0 {
		t.Fatalf("主体在名单里的不自动调查（调了 %d 次）", svc.callCount.Load())
	}
	if len(repo.added) != 1 || repo.added[0].EventType != aiops.TimelineInvestigationSkipped {
		t.Fatalf("时间线记一条：%+v", repo.added)
	}
	var d aiops.InvestigationSkip
	if err := json.Unmarshal([]byte(repo.added[0].Detail), &d); err != nil || d.Reason != aiops.InvestigationSkipTestTool {
		t.Fatalf("原因 test_tool：%+v %v", d, err)
	}
	if got := casefile.TimelineText(repo.added[0]); got == "" || strings.Contains(got, casefiletest.HiddenNS) {
		t.Errorf("给模型的时间线：%q", got)
	}

	// 阳性对照：名单外的主体照常自动调查
	inc2 := &database.AIOpsIncident{ID: "inc-s", ClusterID: "cluster-1", State: "incident", Severity: "critical", Subject: "shop/deployment/web",
		StartedAt: now, CreatedAt: now}
	repo2 := &timelineRepo{MockIncidentRepo: casefiletest.MockIncidentRepo{Incident: inc2, Entities: casefiletest.MakeTestEntities(), Timeline: casefiletest.MakeTestTimeline()}}
	svc2 := newMockAIService(throttleSummary)
	e2 := NewEnricher(casefile.Sources{IncidentRepo: repo2, ReportRepo: &casefiletest.ReportsByIncident{}}, svc2)
	e2.sources.TestTools = casefiletest.HiddenList
	bt2 := &backgroundTrigger{enricher: e2, seen: map[autoDedupKey]time.Time{}}
	bt2.processSync(triggerEvent{IncidentID: "inc-s", Severity: "critical", Trigger: aiops.TriggerIncidentCreated})
	if svc2.callCount.Load() == 0 {
		t.Fatal("名单外的应照常自动调查")
	}
	for _, row := range repo2.added {
		if row.EventType == aiops.TimelineInvestigationSkipped {
			t.Errorf("名单外的不应记跳过：%+v", row)
		}
	}
}
