package actions

import (
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// kindSnap 一种工作负载 shop/web 的快照：available 个副本可用（要 2 个），generation 是设定的代数、observed 是控制器处理到的代数
func kindSnap(kind string, available int32, memLimit string, generation, observed int64) *cluster.ClusterSnapshot {
	replicas := int32(2)
	tpl := cluster.PodTemplate{Containers: []cluster.ContainerDetail{{Name: "web", Image: "web:1", Limits: map[string]string{"memory": memLimit}}}}
	s := &cluster.ClusterSnapshot{}
	switch kind {
	case "Deployment":
		s.Deployments = []cluster.Deployment{{Template: tpl, Spec: cluster.DeploymentSpec{Replicas: &replicas},
			Summary: cluster.DeploymentSummary{Name: "web", Namespace: "shop", Generation: generation, Replicas: replicas, Updated: replicas, Available: available, Unavailable: replicas - available},
			Status:  cluster.DeploymentStatus{ObservedGeneration: observed}}}
	case "StatefulSet":
		s.StatefulSets = []cluster.StatefulSet{{Template: tpl, Spec: cluster.StatefulSetSpec{Replicas: &replicas},
			Summary: cluster.StatefulSetSummary{Name: "web", Namespace: "shop", Generation: generation, Replicas: replicas, Updated: replicas, Available: available},
			Status:  cluster.StatefulSetStatus{ObservedGeneration: observed}}}
	case "DaemonSet":
		s.DaemonSets = []cluster.DaemonSet{{Template: tpl,
			Summary: cluster.DaemonSetSummary{Name: "web", Namespace: "shop", Generation: generation, DesiredNumberScheduled: replicas, UpdatedNumberScheduled: replicas,
				NumberAvailable: available, NumberUnavailable: replicas - available},
			Status: cluster.DaemonSetStatus{ObservedGeneration: observed}}}
	}
	return s
}

func kindMemChange(kind string) *model.PlanChange {
	return &model.PlanChange{Kind: model.ChangeSetResources, Target: model.PlanTarget{Kind: kind, Namespace: "shop", Name: "web"}, Container: "web", Limits: map[string]string{"memory": "1Gi"}}
}

// watchingKind 一种工作负载改内存的方案：批准、执行完，进入观察（设定从第 3 代到第 4 代）
func watchingKind(t *testing.T, kind string) (*harness, *model.ActionPlan) {
	t.Helper()
	h := newHarness(t)
	h.setSnap(kindSnap(kind, 2, "512Mi", 3, 3))
	p := h.approveAndWait(t, h.propose(t, kindMemChange(kind)).ID)
	if p.Status != model.PlanWatching {
		t.Fatalf("进入观察：%s %q", p.Status, lastCode(p))
	}
	return h, p
}

var workloadKinds = []string{"Deployment", "StatefulSet", "DaemonSet"}

// 控制器还只处理到旧的一代：副本与就绪数是改动之前的，看着全好也不判达标、看着不好也不改回；三种工作负载一样
func TestPlan_ControllerBehindIsNotJudged(t *testing.T) {
	for _, kind := range workloadKinds {
		for name, available := range map[string]int32{"旧计数全部可用": 2, "旧计数不够": 1} {
			t.Run(kind+"："+name, func(t *testing.T) {
				h, p := watchingKind(t, kind)
				t0, issued := h.clock, len(h.cmds.reqs)
				h.setSnap(kindSnap(kind, available, "1Gi", 4, 3))
				h.tickAt(t0.Add(time.Minute))
				h.tickAt(t0.Add(10 * time.Minute))
				got := h.get(t, p.ID)
				if got.Status != model.PlanWatching || len(h.cmds.reqs) != issued || countCode(got, model.PlanCodeRolloutDone) != 0 {
					t.Fatalf("控制器还没处理到这次改动：继续等，不当成滚动完成：%s %q，多下发 %d 条", got.Status, lastCode(got), len(h.cmds.reqs)-issued)
				}
				if countCode(got, model.PlanCodeAwaitingController) != 1 {
					t.Errorf("写明在等什么，只记一次：%+v", got.Steps)
				}
			})
		}
	}
}

// 控制器处理到了：从那一刻起重新盯满观察期（刚开始滚动时副本不够不当成没达标），期满照常判
func TestPlan_ControllerCatchesUpRestartsWindow(t *testing.T) {
	for _, kind := range workloadKinds {
		t.Run(kind, func(t *testing.T) {
			h, p := watchingKind(t, kind)
			t0, issued := h.clock, len(h.cmds.reqs)
			h.setSnap(kindSnap(kind, 2, "1Gi", 4, 3))
			h.tickAt(t0.Add(time.Minute))
			h.setSnap(kindSnap(kind, 1, "1Gi", 4, 4)) // 观察期快满时才处理到，刚开始滚动
			caught := t0.Add(9*time.Minute + 50*time.Second)
			h.tickAt(caught)
			h.tickAt(t0.Add(10 * time.Minute))
			if got := h.get(t, p.ID); got.Status != model.PlanWatching || len(h.cmds.reqs) != issued || countCode(got, model.PlanCodeControllerCaughtUp) != 1 {
				t.Fatalf("从处理到的那一刻重新盯：%s %q %+v", got.Status, lastCode(got), got.Steps)
			}
			h.setSnap(kindSnap(kind, 2, "1Gi", 4, 4))
			h.tickAt(caught.Add(5 * time.Minute))
			h.tickAt(caught.Add(10 * time.Minute))
			if got := h.get(t, p.ID); got.Status != model.PlanSucceeded {
				t.Errorf("盯满 10 分钟、副本都起来了 → 达标：%s %q", got.Status, lastCode(got))
			}
		})
	}
}

// 处理到之后副本一直起不来：照常判没达标、改回
func TestPlan_ControllerCaughtUpStillJudgesNotMet(t *testing.T) {
	h, p := watchingKind(t, "Deployment")
	t0 := h.clock
	h.setSnap(kindSnap("Deployment", 1, "1Gi", 4, 3))
	h.tickAt(t0.Add(time.Minute))
	h.setSnap(kindSnap("Deployment", 1, "1Gi", 4, 4))
	h.tickAt(t0.Add(2 * time.Minute))
	h.tickAt(t0.Add(12 * time.Minute))
	if got := h.get(t, p.ID); got.Status != model.PlanRolledBack {
		t.Errorf("副本一直不够 → 改回：%s %q", got.Status, lastCode(got))
	}
}

// 到观察期结束、顺延完也没处理到：如实写「K8s 一直没处理到」，不判达标、不改回
func TestPlan_ControllerNeverCatchesUp(t *testing.T) {
	h, p := watchingKind(t, "Deployment")
	t0, issued := h.clock, len(h.cmds.reqs)
	h.setSnap(kindSnap("Deployment", 2, "1Gi", 4, 3))
	h.tickAt(t0.Add(time.Minute))
	h.tickAt(t0.Add(10*time.Minute + noDataGrace - time.Second))
	if got := h.get(t, p.ID); got.Status != model.PlanWatching {
		t.Fatalf("顺延期内继续等：%s %q", got.Status, lastCode(got))
	}
	h.tickAt(t0.Add(10*time.Minute + noDataGrace))
	got := h.get(t, p.ID)
	if got.Status != model.PlanFailed || lastCode(got) != model.PlanCodeControllerBehind || len(h.cmds.reqs) != issued {
		t.Errorf("如实写没处理到、不改回：%s %q，多下发 %d 条", got.Status, lastCode(got), len(h.cmds.reqs)-issued)
	}
}

// 盯着的期间设定又变了一次（如别处改了别的字段）：那一轮不判，不重新计时；处理到了接着判
func TestPlan_BriefLagLaterDoesNotRestartWindow(t *testing.T) {
	h, p := watchingKind(t, "Deployment")
	t0 := h.clock
	h.setSnap(kindSnap("Deployment", 2, "1Gi", 4, 4))
	h.tickAt(t0.Add(time.Minute)) // 滚动完成
	h.setSnap(kindSnap("Deployment", 1, "1Gi", 5, 4))
	h.tickAt(t0.Add(10 * time.Minute))
	if got := h.get(t, p.ID); got.Status != model.PlanWatching {
		t.Fatalf("这一轮的计数不作数：%s %q", got.Status, lastCode(got))
	}
	h.setSnap(kindSnap("Deployment", 2, "1Gi", 5, 5))
	h.tickAt(t0.Add(10*time.Minute + 30*time.Second))
	got := h.get(t, p.ID)
	if got.Status != model.PlanSucceeded || countCode(got, model.PlanCodeControllerCaughtUp) != 0 {
		t.Errorf("滚动完成之后的短暂落后不重新计时：%s %q", got.Status, lastCode(got))
	}
}

// 旧版 Agent 不报 generation：分不出处理到没有，照旧判
func TestPlan_OldAgentWithoutGenerationJudgedAsBefore(t *testing.T) {
	for _, kind := range workloadKinds {
		h, p := watchingKind(t, kind)
		h.setSnap(kindSnap(kind, 2, "1Gi", 0, 0))
		h.tickAt(h.clock.Add(10 * time.Minute))
		if got := h.get(t, p.ID); got.Status != model.PlanSucceeded {
			t.Errorf("%s：照旧判达标：%s %q", kind, got.Status, lastCode(got))
		}
	}
}

// 控制器落后时服务指标也不现查：判定窗口还没开始
func TestPlan_ControllerBehindDoesNotQueryServices(t *testing.T) {
	h, svc, p := serviceHarness(t, &apm.APMService{Name: "db-api", Namespace: "data", P99Ms: 100, SpanCount: 500})
	s := tracedSnapWith(2, "1Gi", "", time.Time{})
	s.Deployments[0].Summary.Generation, s.Deployments[0].Status.ObservedGeneration = 4, 3
	h.setSnap(s)
	h.tickAt(h.clock.Add(time.Minute))
	h.tickAt(h.clock.Add(11 * time.Minute))
	if got := h.get(t, p.ID); got.Status != model.PlanWatching || len(svc.windows) != 0 {
		t.Errorf("还没开始盯：%s，查了 %d 次", got.Status, len(svc.windows))
	}
}

// 顺延刚好用完的那一轮才处理到：重新盯，不当成一直没处理到
func TestPlan_ControllerCatchesUpAtTheLastMoment(t *testing.T) {
	h, p := watchingKind(t, "Deployment")
	t0 := h.clock
	h.setSnap(kindSnap("Deployment", 2, "1Gi", 4, 3))
	h.tickAt(t0.Add(time.Minute))
	h.setSnap(kindSnap("Deployment", 2, "1Gi", 4, 4))
	h.tickAt(t0.Add(10*time.Minute + noDataGrace))
	if got := h.get(t, p.ID); got.Status != model.PlanWatching || lastCode(got) != model.PlanCodeControllerCaughtUp {
		t.Fatalf("处理到了就重新盯：%s %q", got.Status, lastCode(got))
	}
	h.tickAt(t0.Add(20*time.Minute + noDataGrace))
	if got := h.get(t, p.ID); got.Status != model.PlanSucceeded {
		t.Errorf("盯满后达标：%s %q", got.Status, lastCode(got))
	}
}

// 等控制器的两个标记步不当成又执行了一次：事件时间线只有批准、执行完成与结果
func TestPlan_ControllerMarkersNotInTimeline(t *testing.T) {
	h := newHarness(t)
	tl := h.withTimeline()
	h.setSnap(deploySnap(2, "512Mi"))
	h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	at := func(observed int64) *cluster.ClusterSnapshot {
		s := deploySnap(2, "1Gi")
		s.Deployments[0].Summary.Generation, s.Deployments[0].Status.ObservedGeneration = 4, observed
		return s
	}
	t0 := h.clock
	h.setSnap(at(3))
	h.tickAt(t0.Add(time.Minute))
	h.setSnap(at(4))
	h.tickAt(t0.Add(2 * time.Minute))
	h.tickAt(t0.Add(12 * time.Minute))
	got := tl.kinds(t)
	want := []string{"plan_approved/alice/", "plan_executed//", "plan_succeeded//criteria_met"}
	if !slices.Equal(got, want) {
		t.Errorf("时间线：%v，期望 %v", got, want)
	}
}
