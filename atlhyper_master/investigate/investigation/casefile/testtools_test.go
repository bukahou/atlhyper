package casefile

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/cluster"
	"AtlHyper/model/testtools"
)

// hiddenEvidenceSources 一起名单外的事件：成员、时间线、同时段事件、快照（同节点的 Pod）里都混着名单命名空间的对象
func hiddenEvidenceSources(l testtools.List) (*Sources, string) { return evidenceSources(l, true) }

// evidenceSources withHidden 为假时集群里根本没有名单命名空间的对象（其余相同）
func evidenceSources(l testtools.List, withHidden bool) (*Sources, string) {
	inc := casefiletest.MakeTestIncident()
	inc.Subject, inc.RootCause = "default/deployment/api", "default/pod/api-abc"
	toolPod := casefiletest.PodWith(casefiletest.HiddenNS, "tool-1", cluster.PodContainerDetail{Name: "t", State: "running", RestartCount: 4})
	toolPod.Summary.NodeName = "worker-3"
	apiPod := casefiletest.PodWith("default", "api-abc", cluster.PodContainerDetail{Name: "app", State: "running", RestartCount: 2})
	apiPod.Summary.NodeName = "worker-3"
	started := time.Now().Add(-20 * time.Minute).Truncate(time.Minute)
	repo := &casefiletest.MockIncidentRepo{
		Incident: inc,
		Entities: []*database.AIOpsIncidentEntity{{IncidentID: inc.ID, EntityKey: "default/pod/api-abc", Role: "root_cause"}},
		Timeline: casefiletest.MakeTestTimeline(),
		Listed: []*database.AIOpsIncident{
			{ID: "inc-other", ClusterID: inc.ClusterID, Subject: "shop/deployment/web", State: "warning", Severity: "medium", StartedAt: started},
		},
	}
	snap := &cluster.ClusterSnapshot{Pods: []cluster.Pod{apiPod}, Namespaces: []cluster.Namespace{{Summary: cluster.NamespaceSummary{Name: "default"}}}}
	if withHidden {
		repo.Entities = append(repo.Entities, &database.AIOpsIncidentEntity{IncidentID: inc.ID, EntityKey: casefiletest.HiddenNS + "/pod/tool-1", Role: "affected"})
		repo.Timeline = append(repo.Timeline, &database.AIOpsIncidentTimeline{ID: 4, IncidentID: inc.ID, Timestamp: repo.Timeline[2].Timestamp.Add(time.Minute),
			EventType: "anomaly_detected", EntityKey: casefiletest.HiddenNS + "/pod/tool-1", Detail: "重启次数超过基线"})
		repo.Listed = append(repo.Listed, &database.AIOpsIncident{ID: "inc-tool", ClusterID: inc.ClusterID, Subject: casefiletest.HiddenNS + "/deployment/tool", State: "warning", Severity: "medium", StartedAt: started})
		snap.Pods = append(snap.Pods, toolPod)
		snap.Namespaces = append(snap.Namespaces, cluster.Namespace{Summary: cluster.NamespaceSummary{Name: casefiletest.HiddenNS}})
	}
	e := &Sources{IncidentRepo: repo}
	e.Store = &casefiletest.SnapshotStore{Snap: snap}
	e.TestTools = l
	return e, inc.ID
}

// 调查上下文按名单藏之后，与集群里根本没有名单对象时逐字相同：成员个数、时间线条数、同时段事件个数等「数」跟着减
func TestIncidentContextHiddenMatchesClusterWithoutThem(t *testing.T) {
	hidden, id := evidenceSources(casefiletest.HiddenList, true)
	clean, cleanID := evidenceSources(testtools.List{}, false)
	if got, want := renderedContext(t, hidden, id), renderedContext(t, clean, cleanID); got != want {
		t.Errorf("与集群里没有名单对象时不同：\n%s", lineDiff(got, want))
	}
}

func renderedContext(t *testing.T, e *Sources, id string) string {
	t.Helper()
	ev, err := e.AssembleIncidentContext(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	p := e.BuildPromptWithTruncation(ev)
	return p.System + "\n" + p.User
}

// 调查上下文（后台摘要、深度分析、复盘共用这一份）：成员、同时段事件、快照里名单命名空间的对象都不出现；
// 名单为空时照常出现（阳性对照）；名单外的照留
func TestIncidentContextHidesTestToolNamespaces(t *testing.T) {
	e, id := hiddenEvidenceSources(casefiletest.HiddenList)
	got := renderedContext(t, e, id)
	if strings.Contains(got, casefiletest.HiddenNS) || strings.Contains(got, "inc-tool") {
		t.Errorf("上下文里有名单里的对象：\n%s", got)
	}
	if !strings.Contains(got, "api-abc") || !strings.Contains(got, "shop") {
		t.Errorf("名单外的应照留：\n%s", got)
	}
	e, id = hiddenEvidenceSources(testtools.List{})
	if got := renderedContext(t, e, id); !strings.Contains(got, casefiletest.HiddenNS) {
		t.Errorf("阳性对照：名单为空时应看得到：\n%s", got)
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
	annotate := func(l testtools.List) *IncidentEvidence {
		e, id := evidenceSources(l, false)
		store := e.Store.(*casefiletest.SnapshotStore)
		store.Snap.Pods[0].Annotations = map[string]string{toolKey: "registry.example.com/app:1.0", keepKey: "k"}
		store.Snap.Pods[0].Containers[0].Image = "registry.example.com/pause:3"
		ev, err := e.AssembleIncidentContext(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		if p := e.BuildPromptWithTruncation(ev); strings.Contains(p.System+p.User, toolKey) {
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
