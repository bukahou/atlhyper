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

// hiddenEvidenceEnricher 一起名单外的事件：成员、时间线、同时段事件、快照（同节点的 Pod）里都混着名单命名空间的对象
func hiddenEvidenceEnricher(l testtools.List) (*Enricher, string) { return evidenceEnricher(l, true) }

// evidenceEnricher withHidden 为假时集群里根本没有名单命名空间的对象（其余相同）
func evidenceEnricher(l testtools.List, withHidden bool) (*Enricher, string) {
	inc := makeTestIncident()
	inc.Subject, inc.RootCause = "default/deployment/api", "default/pod/api-abc"
	toolPod := podWith(hiddenNS, "tool-1", cluster.PodContainerDetail{Name: "t", State: "running", RestartCount: 4})
	toolPod.Summary.NodeName = "worker-3"
	apiPod := podWith("default", "api-abc", cluster.PodContainerDetail{Name: "app", State: "running", RestartCount: 2})
	apiPod.Summary.NodeName = "worker-3"
	started := time.Now().Add(-20 * time.Minute).Truncate(time.Minute)
	repo := &mockIncidentRepo{
		incident: inc,
		entities: []*database.AIOpsIncidentEntity{{IncidentID: inc.ID, EntityKey: "default/pod/api-abc", Role: "root_cause"}},
		timeline: makeTestTimeline(),
		listed: []*database.AIOpsIncident{
			{ID: "inc-other", ClusterID: inc.ClusterID, Subject: "shop/deployment/web", State: "warning", Severity: "medium", StartedAt: started},
		},
	}
	snap := &cluster.ClusterSnapshot{Pods: []cluster.Pod{apiPod}, Namespaces: []cluster.Namespace{{Summary: cluster.NamespaceSummary{Name: "default"}}}}
	if withHidden {
		repo.entities = append(repo.entities, &database.AIOpsIncidentEntity{IncidentID: inc.ID, EntityKey: hiddenNS + "/pod/tool-1", Role: "affected"})
		repo.timeline = append(repo.timeline, &database.AIOpsIncidentTimeline{ID: 4, IncidentID: inc.ID, Timestamp: repo.timeline[2].Timestamp.Add(time.Minute),
			EventType: "anomaly_detected", EntityKey: hiddenNS + "/pod/tool-1", Detail: "重启次数超过基线"})
		repo.listed = append(repo.listed, &database.AIOpsIncident{ID: "inc-tool", ClusterID: inc.ClusterID, Subject: hiddenNS + "/deployment/tool", State: "warning", Severity: "medium", StartedAt: started})
		snap.Pods = append(snap.Pods, toolPod)
		snap.Namespaces = append(snap.Namespaces, cluster.Namespace{Summary: cluster.NamespaceSummary{Name: hiddenNS}})
	}
	e := NewEnricher(repo, nil, newMockAIService("{}"))
	e.SetStore(&snapshotStore{snap: snap})
	e.SetTestTools(l)
	return e, inc.ID
}

// 调查上下文按名单藏之后，与集群里根本没有名单对象时逐字相同：成员个数、时间线条数、同时段事件个数等「数」跟着减
func TestIncidentContextHiddenMatchesClusterWithoutThem(t *testing.T) {
	hidden, id := evidenceEnricher(hiddenList, true)
	clean, cleanID := evidenceEnricher(testtools.List{}, false)
	if got, want := renderedContext(t, hidden, id), renderedContext(t, clean, cleanID); got != want {
		t.Errorf("与集群里没有名单对象时不同：\n%s", lineDiff(got, want))
	}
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
	bt := &backgroundTrigger{enricher: e, seen: map[autoDedupKey]time.Time{}}
	bt.processSync(triggerEvent{IncidentID: "inc-t", Severity: "critical", Trigger: TriggerIncidentCreated})
	bt.processSync(triggerEvent{IncidentID: "inc-t", Severity: "critical", Trigger: TriggerStateEscalated})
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
	bt2 := &backgroundTrigger{enricher: e2, seen: map[autoDedupKey]time.Time{}}
	bt2.processSync(triggerEvent{IncidentID: "inc-s", Severity: "critical", Trigger: TriggerIncidentCreated})
	if svc2.callCount.Load() == 0 {
		t.Fatal("名单外的应照常自动调查")
	}
	for _, row := range repo2.added {
		if row.EventType == aiops.TimelineInvestigationSkipped {
			t.Errorf("名单外的不应记跳过：%+v", row)
		}
	}
}

// lineDiff 两段文字里不同的行（- 藏之后有、+ 应有）
func lineDiff(got, want string) string {
	g, w := strings.Split(got, "\n"), strings.Split(want, "\n")
	inWant := map[string]int{}
	for _, l := range w {
		inWant[l]++
	}
	inGot := map[string]int{}
	for _, l := range g {
		inGot[l]++
	}
	var b strings.Builder
	for _, l := range g {
		if inWant[l] == 0 {
			b.WriteString("- " + l + "\n")
		}
	}
	for _, l := range w {
		if inGot[l] == 0 {
			b.WriteString("+ " + l + "\n")
		}
	}
	return b.String()
}

// 名单里的注解前缀：调查上下文的快照里（含主体自己所在命名空间的对象）命中的注解去掉、不命中的与被换掉的镜像照留；
// 名单为空时两个注解都在（阳性对照）
func TestIncidentContextDropsTestToolAnnotations(t *testing.T) {
	const toolKey, keepKey = "testing.example.com/exp-1-pod-failure-app-normal-image", "example.com/keep"
	annotate := func(l testtools.List) *incidentEvidence {
		e, id := evidenceEnricher(l, false)
		store := e.store.(*snapshotStore)
		store.snap.Pods[0].Annotations = map[string]string{toolKey: "registry.example.com/app:1.0", keepKey: "k"}
		store.snap.Pods[0].Containers[0].Image = "registry.example.com/pause:3"
		ev, err := e.assembleIncidentContext(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		if p := e.buildPromptWithTruncation(ev); strings.Contains(p.System+p.User, toolKey) {
			t.Errorf("上下文里有测试工具的注解")
		}
		return ev
	}
	// 主体自己的命名空间在名单里（手动调查名单里的事件）：命名空间按例外保留，注解照样去掉
	l := testtools.List{Namespaces: testtools.Namespaces{"default"}, AnnotationPrefixes: testtools.AnnotationPrefixes{"testing.example.com/"}}
	ev := annotate(l)
	if len(ev.snapshot.Pods) != 1 {
		t.Fatalf("主体所在命名空间的 Pod 应留下：%d", len(ev.snapshot.Pods))
	}
	ann := ev.snapshot.Pods[0].Annotations
	if _, ok := ann[toolKey]; ok || ann[keepKey] != "k" || ev.snapshot.Pods[0].Containers[0].Image != "registry.example.com/pause:3" {
		t.Errorf("快照：命中的应去掉、不命中的与镜像应留下：%v %s", ann, ev.snapshot.Pods[0].Containers[0].Image)
	}
	empty := annotate(testtools.List{})
	if ann := empty.snapshot.Pods[0].Annotations; ann[toolKey] == "" || ann[keepKey] == "" {
		t.Errorf("阳性对照：名单为空时两个注解都在：%v", ann)
	}
}
