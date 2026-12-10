package enricher

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/testtools"
)

const hiddenNS = "example-testing"

var hiddenList = testtools.List{Namespaces: testtools.Namespaces{hiddenNS}}

// hiddenEvidenceEnricher 一起名单外的事件：成员、同时段事件、快照（同节点的 Pod）里都混着名单命名空间的对象
func hiddenEvidenceEnricher(l testtools.List) (*Enricher, string) {
	inc := makeTestIncident()
	inc.Subject, inc.RootCause = "default/deployment/api", "default/pod/api-abc"
	toolPod := podWith(hiddenNS, "tool-1", cluster.PodContainerDetail{Name: "t", State: "running", RestartCount: 4})
	toolPod.Summary.NodeName = "worker-3"
	apiPod := podWith("default", "api-abc", cluster.PodContainerDetail{Name: "app", State: "running", RestartCount: 2})
	apiPod.Summary.NodeName = "worker-3"
	repo := &mockIncidentRepo{
		incident: inc,
		entities: []*database.AIOpsIncidentEntity{
			{IncidentID: inc.ID, EntityKey: "default/pod/api-abc", Role: "root_cause"},
			{IncidentID: inc.ID, EntityKey: hiddenNS + "/pod/tool-1", Role: "affected"},
		},
		timeline: makeTestTimeline(),
		listed: []*database.AIOpsIncident{
			{ID: "inc-other", ClusterID: inc.ClusterID, Subject: "shop/deployment/web", State: "warning", Severity: "medium", StartedAt: time.Now().Add(-20 * time.Minute)},
			{ID: "inc-tool", ClusterID: inc.ClusterID, Subject: hiddenNS + "/deployment/tool", State: "warning", Severity: "medium", StartedAt: time.Now().Add(-20 * time.Minute)},
		},
	}
	e := NewEnricher(repo, nil, newMockAIService("{}"))
	e.SetStore(&snapshotStore{snap: &cluster.ClusterSnapshot{Pods: []cluster.Pod{apiPod, toolPod},
		Namespaces: []cluster.Namespace{{Summary: cluster.NamespaceSummary{Name: "default"}}, {Summary: cluster.NamespaceSummary{Name: hiddenNS}}}}})
	e.SetTestTools(l)
	return e, inc.ID
}

func renderedContext(t *testing.T, e *Enricher, id string) string {
	t.Helper()
	ev, err := e.assembleIncidentContext(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	p := e.buildPromptWithTruncation(ev)
	return p.System + "\n" + p.User
}

// 调查上下文（后台摘要、深度分析、复盘共用这一份）：成员、同时段事件、快照里名单命名空间的对象都不出现；
// 名单为空时照常出现（阳性对照）；名单外的照留
func TestIncidentContextHidesTestToolNamespaces(t *testing.T) {
	e, id := hiddenEvidenceEnricher(hiddenList)
	got := renderedContext(t, e, id)
	if strings.Contains(got, hiddenNS) || strings.Contains(got, "inc-tool") {
		t.Errorf("上下文里有名单里的对象：\n%s", got)
	}
	if !strings.Contains(got, "api-abc") || !strings.Contains(got, "shop") {
		t.Errorf("名单外的应照留：\n%s", got)
	}
	e, id = hiddenEvidenceEnricher(testtools.List{})
	if got := renderedContext(t, e, id); !strings.Contains(got, hiddenNS) {
		t.Errorf("阳性对照：名单为空时应看得到：\n%s", got)
	}
}

// 主体在名单命名空间里的事件：不自动调查（不调模型），时间线记一条 test_tool；名单外的照常自动调查
func TestBackgroundTrigger_TestToolSubjectSkipped(t *testing.T) {
	now := time.Now().UTC()
	inc := &database.AIOpsIncident{ID: "inc-t", ClusterID: "cluster-1", State: "incident", Severity: "critical", Subject: hiddenNS + "/deployment/tool",
		StartedAt: now, CreatedAt: now}
	repo := &timelineRepo{mockIncidentRepo: mockIncidentRepo{incident: inc, entities: makeTestEntities(), timeline: makeTestTimeline()}}
	svc := newMockAIService(`{"summary":"s","rootCauseAnalysis":"r","recommendations":[]}`)
	e := NewEnricher(repo, &reportsByIncident{}, svc)
	e.SetTestTools(hiddenList)
	bt := &backgroundTrigger{enricher: e, seen: map[string]time.Time{}}
	bt.process(triggerEvent{IncidentID: "inc-t", Severity: "critical", Trigger: TriggerIncidentCreated})
	bt.process(triggerEvent{IncidentID: "inc-t", Severity: "critical", Trigger: TriggerStateEscalated})
	if svc.callCount != 0 {
		t.Fatalf("主体在名单里的不自动调查（调了 %d 次）", svc.callCount)
	}
	if len(repo.added) != 1 || repo.added[0].EventType != aiops.TimelineInvestigationSkipped {
		t.Fatalf("时间线记一条：%+v", repo.added)
	}
	var d aiops.InvestigationSkip
	if err := json.Unmarshal([]byte(repo.added[0].Detail), &d); err != nil || d.Reason != aiops.InvestigationSkipTestTool {
		t.Fatalf("原因 test_tool：%+v %v", d, err)
	}
	if got := timelineText(repo.added[0]); got == "" || strings.Contains(got, hiddenNS) {
		t.Errorf("给模型的时间线：%q", got)
	}

	// 阳性对照：名单外的主体照常自动调查
	inc2 := &database.AIOpsIncident{ID: "inc-s", ClusterID: "cluster-1", State: "incident", Severity: "critical", Subject: "shop/deployment/web",
		StartedAt: now, CreatedAt: now}
	repo2 := &timelineRepo{mockIncidentRepo: mockIncidentRepo{incident: inc2, entities: makeTestEntities(), timeline: makeTestTimeline()}}
	svc2 := newMockAIService(`{"summary":"s","rootCauseAnalysis":"r","recommendations":[]}`)
	e2 := NewEnricher(repo2, &reportsByIncident{}, svc2)
	e2.SetTestTools(hiddenList)
	bt2 := &backgroundTrigger{enricher: e2, seen: map[string]time.Time{}}
	bt2.process(triggerEvent{IncidentID: "inc-s", Severity: "critical", Trigger: TriggerIncidentCreated})
	if svc2.callCount == 0 {
		t.Fatal("名单外的应照常自动调查")
	}
	for _, row := range repo2.added {
		if row.EventType == aiops.TimelineInvestigationSkipped {
			t.Errorf("名单外的不应记跳过：%+v", row)
		}
	}
}
