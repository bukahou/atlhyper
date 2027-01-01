package core

import (
	"context"
	"fmt"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/cogroup"
	"AtlHyper/atlhyper_master/detect/aiops/nodedown"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/kube"
)

// 一台节点重启时的形状（按一次真实的重启：节点 18 个 Deployment、7 个 DaemonSet、3 个 StatefulSet 的 Pod 与 1 个静态 Pod 各开一起，
// 9 个端点在这台节点上的 Service 晚一点各开一起；名字是代号）
type nodeRebootFixture struct {
	snap        *cluster.ClusterSnapshot
	workloads   []aiops.IncidentTransition // 29 起：主体是工作负载（静态 Pod 是 Pod 自己），根因是这台节点上的 Pod
	services    []aiops.IncidentTransition // 9 起
	otherNode   aiops.IncidentTransition   // 对照：别的节点上的 Pod
	otherSvc    aiops.IncidentTransition   // 对照：端点都在别的节点上的 Service
	down, back  time.Time
	openedTimes []time.Time
}

func readyNode(name, status string, since time.Time) cluster.Node {
	return cluster.Node{Summary: cluster.NodeSummary{Name: name, Ready: status},
		Conditions: []cluster.NodeCondition{{Type: "Ready", Status: status, LastTransitionTime: since}}}
}

func newNodeRebootFixture() nodeRebootFixture {
	f := nodeRebootFixture{down: time.Date(2026, 12, 9, 9, 1, 30, 0, time.UTC), back: time.Date(2026, 12, 9, 9, 2, 56, 0, time.UTC)}
	snap := &cluster.ClusterSnapshot{Nodes: []cluster.Node{readyNode("node-a", "True", f.back), readyNode("node-b", "True", f.back.Add(-48*time.Hour))}}
	kinds := []struct {
		kind  string
		count int
	}{{"deployment", 18}, {"daemonset", 7}, {"statefulset", 3}, {"pod", 1}}
	// 开立时刻：27 起同一秒、3 起 10 秒后（其中 2 起是这 29 起里的最后 2 个）
	opened := time.Date(2026, 12, 9, 9, 3, 34, 0, time.UTC)
	n := 0
	for _, k := range kinds {
		for i := 0; i < k.count; i++ {
			n++
			ns := fmt.Sprintf("ns-%02d", n)
			pod := fmt.Sprintf("app-%02d-0", n)
			snap.Pods = append(snap.Pods, cluster.Pod{Summary: cluster.PodSummary{Namespace: ns, Name: pod, NodeName: "node-a"},
				Labels: map[string]string{"app": fmt.Sprintf("app-%02d", n)}})
			subject := aiops.EntityKey(ns, k.kind, fmt.Sprintf("app-%02d", n))
			if k.kind == "pod" {
				subject = aiops.EntityKey(ns, "pod", pod)
			}
			at := opened
			if n > 27 {
				at = opened.Add(10 * time.Second)
			}
			root := aiops.EntityKey(ns, "pod", pod)
			f.workloads = append(f.workloads, aiops.IncidentTransition{Kind: aiops.TransitionCreated, IncidentID: fmt.Sprintf("inc-w%02d", n), ClusterID: "c1",
				SubjectKey: subject, RootCause: root, Members: []string{root}, FromState: aiops.StateHealthy, ToState: aiops.StateWarning, Severity: "medium", At: at,
				Problem: &aiops.IncidentProblem{Signal: aiops.SignalRestarts}})
		}
	}
	// 9 个 Service：端点是上面这台节点上的 Pod（7 个带 EndpointSlice，2 个没带、按选择器认）；7 起 1 分 30 秒后、1 起再晚 1 分钟、1 起与工作负载同时
	for i := 1; i <= 9; i++ {
		ns := fmt.Sprintf("ns-%02d", i)
		svc := cluster.Service{Summary: cluster.ServiceSummary{Namespace: ns, Name: fmt.Sprintf("svc-%02d", i)}, Selector: map[string]string{"app": fmt.Sprintf("app-%02d", i)}}
		if i <= 7 {
			svc.Backends = &cluster.ServiceBackends{Endpoints: []cluster.BackendEndpoint{{Address: "10.244.0.1", Ready: false, NodeName: "node-a",
				TargetRef: &kube.K8sRef{Kind: "Pod", Namespace: ns, Name: fmt.Sprintf("app-%02d-0", i)}}}}
		}
		snap.Services = append(snap.Services, svc)
		at := opened.Add(90 * time.Second)
		switch i {
		case 8:
			at = opened.Add(150 * time.Second)
		case 9:
			at = opened.Add(10 * time.Second)
		}
		key := aiops.EntityKey(ns, "service", svc.Summary.Name)
		f.services = append(f.services, aiops.IncidentTransition{Kind: aiops.TransitionCreated, IncidentID: fmt.Sprintf("inc-s%02d", i), ClusterID: "c1",
			SubjectKey: key, RootCause: key, Members: []string{key}, FromState: aiops.StateHealthy, ToState: aiops.StateWarning, Severity: "low", At: at})
	}
	// 对照：别的节点上的 Pod、端点都在别的节点上的 Service
	snap.Pods = append(snap.Pods, cluster.Pod{Summary: cluster.PodSummary{Namespace: "ns-x", Name: "other-0", NodeName: "node-b"}, Labels: map[string]string{"app": "other"}})
	snap.Services = append(snap.Services, cluster.Service{Summary: cluster.ServiceSummary{Namespace: "ns-x", Name: "other"}, Selector: map[string]string{"app": "other"}})
	f.otherNode = aiops.IncidentTransition{Kind: aiops.TransitionCreated, IncidentID: "inc-x1", ClusterID: "c1", SubjectKey: "ns-x/pod/other-0", RootCause: "ns-x/pod/other-0",
		Members: []string{"ns-x/pod/other-0"}, FromState: aiops.StateHealthy, ToState: aiops.StateWarning, Severity: "medium", At: opened}
	f.otherSvc = aiops.IncidentTransition{Kind: aiops.TransitionCreated, IncidentID: "inc-x2", ClusterID: "c1", SubjectKey: "ns-x/service/other", RootCause: "ns-x/service/other",
		Members: []string{"ns-x/service/other"}, FromState: aiops.StateHealthy, ToState: aiops.StateWarning, Severity: "low", At: opened.Add(90 * time.Second)}
	f.snap = snap
	return f
}

// 一台节点重启：现场先看到不就绪、再看到回来与重启（内核换了）；节点那一起比 27 起组员晚开立。
// 归组后只剩一个代表（节点那一起），其余 38 起都是组员（不自动调查）；别的节点上的对照不归进来
func TestNodeGroup_RebootShape(t *testing.T) {
	ctx := context.Background()
	f := newNodeRebootFixture()
	repo := openIncidentRepo(t)
	e := newIncidentEngine(repo)
	e.coGroups = cogroup.NewTracker()
	e.coGroups.SetExclude(func(string, string) bool { return false })
	e.nodeDowns = nodedown.NewTracker()
	e.store = replicaSnapStore{snap: f.snap}
	var members []aiops.IncidentCoGroupMember
	e.SubscribeCoGroups(func(m aiops.IncidentCoGroupMember) { members = append(members, m) })

	// 现场：09:01:30 不就绪；09:02:56 回来；09:03:05 变更记录器比出重启
	notReady := &cluster.ClusterSnapshot{Nodes: []cluster.Node{readyNode("node-a", "Unknown", f.down), readyNode("node-b", "True", f.back.Add(-48*time.Hour))}}
	e.nodeDowns.Observe("c1", notReady, nil, f.down.Add(3*time.Second))
	reboot := aiops.NodeReboot{ClusterID: "c1", Node: "node-a", At: f.back, KernelFrom: "k-43", KernelTo: "k-44"}
	e.nodeDowns.Observe("c1", f.snap, []aiops.NodeReboot{reboot}, f.back.Add(9*time.Second))

	for _, tr := range f.workloads[:27] {
		e.OnTransition(ctx, tr, nil)
	}
	e.OnTransition(ctx, f.otherNode, nil)
	nodeIncident := aiops.IncidentTransition{Kind: aiops.TransitionCreated, IncidentID: "inc-node", ClusterID: "c1", SubjectKey: "_cluster/node/node-a",
		RootCause: "_cluster/node/node-a", Members: []string{"_cluster/node/node-a"}, FromState: aiops.StateHealthy, ToState: aiops.StateWarning,
		Severity: "high", At: f.workloads[0].At.Add(5 * time.Second), Problem: &aiops.IncidentProblem{Signal: aiops.SignalNodeDown, Reason: nodedown.ReasonRebooted}}
	e.OnTransition(ctx, nodeIncident, nil)
	for _, tr := range append(append([]aiops.IncidentTransition{}, f.workloads[27:]...), f.services...) {
		e.OnTransition(ctx, tr, nil)
	}
	// 节点已经算完（回来超过 3 分钟）后才开立的那一起 Service 也归进来：归组认节点还要再认 15 分钟
	e.nodeDowns.Observe("c1", f.snap, []aiops.NodeReboot{reboot}, f.back.Add(5*time.Minute))
	e.OnTransition(ctx, f.otherSvc, nil)

	rows, err := repo.ListCoGroup(ctx, "inc-node")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 39 {
		t.Fatalf("节点那一起 + 38 起组员：%d 起", len(rows))
	}
	for _, id := range []string{"inc-x1", "inc-x2"} {
		if h := e.CoGroupHold(id); h.GroupID != "" {
			t.Errorf("别的节点上的对照不归进来：%s %+v", id, h)
		}
	}
	reps, grouped := 0, 0
	for _, row := range rows {
		h := e.CoGroupHold(row.ID)
		switch {
		case h.Representative:
			reps++
			if row.ID != "inc-node" {
				t.Errorf("代表是节点那一起：%s", row.ID)
			}
		case h.GroupID == "inc-node":
			grouped++
		}
		if !cogroup.IsNodeRule(row.CoGroupRule) {
			t.Errorf("规则落库（重启后放回用）：%s %q", row.ID, row.CoGroupRule)
		}
	}
	if reps != 1 || grouped != 38 {
		t.Errorf("只剩一个代表：代表 %d，组员 %d", reps, grouped)
	}
	d, _ := e.GetIncidentDetail(ctx, "inc-w01")
	if d == nil || d.CoGroup == nil || d.CoGroup.ID != "inc-node" || d.CoGroup.Kind != model.CoGroupKindNode || d.CoGroup.Size != 39 {
		t.Errorf("详情里的组：%+v", d.CoGroup)
	}
	if len(members) == 0 || members[0].IncidentID != "inc-node" || members[0].GroupID != "inc-node" {
		t.Errorf("组成时节点那一起排第一发给订阅者：%+v", members[:min(len(members), 2)])
	}

	// 重启后放回：组员与代表认得出，之后开立的照样加入
	restarted := newIncidentEngine(repo)
	restarted.coGroups = cogroup.NewTracker()
	restarted.reloadCoGroups()
	if h := restarted.CoGroupHold("inc-node"); !h.Representative {
		t.Errorf("重启后代表认得出：%+v", h)
	}
	if h := restarted.CoGroupHold("inc-s05"); h.GroupID != "inc-node" || h.Representative {
		t.Errorf("重启后组员认得出：%+v", h)
	}
}
