package actions

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

const agentManager = "atlhyper-agent"

// writer 一个管着 fields 的管理者，在 at 最后写过
func writer(name string, at time.Time, fields ...string) cluster.FieldManager {
	return cluster.FieldManager{Manager: name, Operation: "Update", Time: &at, Fields: fields}
}

// markedBy 对象带着指令 cmdID 的标记（issued 建立、wrote 写上），另有这些管理者
func markedBy(s *cluster.ClusterSnapshot, cmdID string, issued, wrote time.Time, agentOwns []string, others ...cluster.FieldManager) *cluster.ClusterSnapshot {
	d := &s.Deployments[0]
	d.Annotations = map[string]string{command.AnnotationCommandID: cmdID, command.AnnotationCommandIssuedAt: issued.Format(time.RFC3339Nano)}
	d.FieldManagers = append([]cluster.FieldManager{writer(agentManager, wrote, append([]string{cluster.FieldAnnotation(command.AnnotationCommandID)}, agentOwns...)...)}, others...)
	return s
}

// 观察期里方案改的字段又被别人写过（现值又改回了同样的也算）→ 当场停下、写明是谁和什么时候，不改回去；
// 只动了别的字段、或写在方案之前的不算；旧版 Agent 不报字段时照旧只比现值
func TestTakenOver_FieldRewritten(t *testing.T) {
	memory := cluster.FieldResource("postgres", "limits", "memory")
	for name, tc := range map[string]struct {
		snap   func(cmdID string, wrote, later time.Time) *cluster.ClusterSnapshot
		status string
		code   string
		by     string // 谁；空 = 没有
		sent   int    // 改回去的指令
	}{
		"改走又改回同样的值": {func(cmd string, wrote, later time.Time) *cluster.ClusterSnapshot {
			return markedBy(deploySnap(1, "1Gi"), cmd, wrote, wrote, nil, writer("kubectl-edit", later, memory))
		}, model.PlanFailed, model.PlanCodeChangedElsewhere, "kubectl-edit", 0},
		"写成同样数量的另一种写法": {func(cmd string, wrote, later time.Time) *cluster.ClusterSnapshot {
			return markedBy(deploySnap(1, "1048576Ki"), cmd, wrote, wrote, nil, writer("kubectl-edit", later, memory))
		}, model.PlanFailed, model.PlanCodeChangedElsewhere, "kubectl-edit", 0},
		"对照：没人动过，写法不同数量相同照常改回去": {func(cmd string, wrote, _ time.Time) *cluster.ClusterSnapshot {
			return markedBy(deploySnap(1, "1048576Ki"), cmd, wrote, wrote, []string{memory})
		}, model.PlanRolledBack, "", "", 1},
		"只动了别的字段": {func(cmd string, wrote, later time.Time) *cluster.ClusterSnapshot {
			return markedBy(deploySnap(1, "1Gi"), cmd, wrote, wrote, []string{memory}, writer("kube-controller-manager", later, cluster.FieldReplicas))
		}, model.PlanRolledBack, "", "", 1},
		"原来就是这个值、早就归别人写": {func(cmd string, wrote, _ time.Time) *cluster.ClusterSnapshot {
			return markedBy(deploySnap(1, "1Gi"), cmd, wrote, wrote, nil, writer("kubectl", wrote.Add(-time.Hour), memory))
		}, model.PlanRolledBack, "", "", 1},
		"旧版 Agent 不报字段": {func(cmd string, wrote, later time.Time) *cluster.ClusterSnapshot {
			s := markedBy(deploySnap(1, "1Gi"), cmd, wrote, wrote, nil, writer("kubectl-edit", later))
			s.Deployments[0].FieldManagers[0].Fields = nil
			return s
		}, model.PlanRolledBack, "", "", 1},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			tl := h.withTimeline()
			p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
			sent, wrote := h.issued(), h.clock
			h.clock = h.clock.Add(11 * time.Minute)
			later := wrote.Add(3 * time.Minute)
			h.setSnap(takenAt(tc.snap(executingCommand(p), wrote, later), h.clock, false))
			tickAndSettle(h.svc)
			got := h.get(t, p.ID)
			if got.Status != tc.status || lastCode(got) != tc.code || h.issued()-sent != tc.sent {
				t.Fatalf("%s %q，改回去发了 %d 条；期望 %s %q %d", got.Status, lastCode(got), h.issued()-sent, tc.status, tc.code, tc.sent)
			}
			by := lastStep(got).TakenOver
			switch {
			case tc.by == "" && by != nil:
				t.Errorf("没有被接管：%+v", by)
			case tc.by != "" && (by == nil || *by != model.PlanTakenOver{Kind: model.PlanTakenByWriter, By: tc.by, At: later.Format(time.RFC3339)}):
				t.Errorf("写明是谁、什么时候：%+v", by)
			}
			if tc.by != "" && tl.rows[len(tl.rows)-1].Detail == "" {
				t.Error("时间线带上是谁")
			}
		})
	}
}

// 不等期满：被别人写过的那一轮就停下，腾出对象
func TestTakenOver_StopsBeforeDue(t *testing.T) {
	h := newHarness(t)
	p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	wrote := h.clock
	h.clock = h.clock.Add(2 * time.Minute)
	h.setSnap(takenAt(markedBy(deploySnap(2, "1Gi"), executingCommand(p), wrote, wrote, nil,
		writer("argocd-controller", wrote.Add(time.Minute), cluster.FieldResource("postgres", "limits", "memory"))), h.clock, false))
	tickAndSettle(h.svc)
	if got := h.get(t, p.ID); got.Status != model.PlanFailed || lastStep(got).TakenOver == nil || lastStep(got).TakenOver.By != "argocd-controller" {
		t.Errorf("%s %+v", got.Status, lastStep(got))
	}
}

// AtlHyper 自己的另一条指令（页面上直接操作的）在方案之后改过同一个字段 → 停下；改的是别的、比方案早的不算；查不到改了什么按改了算
func TestTakenOver_AnotherCommand(t *testing.T) {
	const other = "cmd-page"
	for name, tc := range map[string]struct {
		row   *database.CommandHistory
		early bool
		taken bool
	}{
		"改了同一个容器的资源": {&database.CommandHistory{CommandID: other, Action: command.ActionSetResources, Params: `{"container":"postgres"}`}, false, true},
		"改的是别的容器":    {&database.CommandHistory{CommandID: other, Action: command.ActionSetResources, Params: `{"container":"sidecar"}`}, false, false},
		"只是重启":       {&database.CommandHistory{CommandID: other, Action: command.ActionRestart}, false, false},
		"查不到改了什么":    {nil, false, true},
		"比方案的指令早":    {nil, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
			records := &fakeRecords{rows: map[string]*database.CommandHistory{}}
			if tc.row != nil {
				records.rows[other] = tc.row
			}
			h.svc.SetCommandRecords(records)
			issued := h.clock.Add(time.Minute)
			if tc.early {
				issued = h.clock.Add(-time.Hour)
			}
			h.clock = h.clock.Add(2 * time.Minute)
			h.setSnap(takenAt(markedBy(deploySnap(2, "1Gi"), other, issued, issued, nil), h.clock, false))
			tickAndSettle(h.svc)
			got := h.get(t, p.ID)
			if taken := got.Status == model.PlanFailed; taken != tc.taken {
				t.Fatalf("%s %q", got.Status, lastCode(got))
			}
			if by := lastStep(got).TakenOver; tc.taken && (by == nil || by.Kind != model.PlanTakenByCommand || by.By != other) {
				t.Errorf("写明是哪条指令：%+v", by)
			}
		})
	}
}

// 要改的容器被改名或删掉：对象变了、没法判，不记达标、也不改回去
func TestTakenOver_ContainerGone(t *testing.T) {
	image := model.PlanChange{Kind: model.ChangeUpdateImage, Target: model.PlanTarget{Kind: "Deployment", Namespace: "data", Name: "db"}, Container: "postgres", Image: "postgres:17"}
	for name, change := range map[string]*model.PlanChange{"改内存": memChange("1Gi"), "换镜像": &image} {
		for _, available := range []int32{2, 1} {
			h := newHarness(t)
			p := h.approveAndWait(t, h.propose(t, change).ID)
			sent := h.issued()
			h.clock = h.clock.Add(11 * time.Minute)
			s := takenAt(deploySnap(available, "1Gi"), h.clock, false)
			s.Deployments[0].Template.Containers[0].Name = "pg"
			h.setSnap(s)
			tickAndSettle(h.svc)
			if got := h.get(t, p.ID); got.Status != model.PlanFailed || lastCode(got) != model.PlanCodeContainerGone || h.issued() != sent {
				t.Errorf("%s（可用 %d）：%s %q", name, available, got.Status, lastCode(got))
			}
		}
	}
}

// 对象被删掉重建：停下、写明新对象什么时候建的
func TestTakenOver_ReplacedSaysWhen(t *testing.T) {
	h := newHarness(t)
	const oldUID, newUID = "00000000-0000-0000-0000-000000000001", "00000000-0000-0000-0000-000000000002"
	h.setSnap(identified(deploySnap(2, "512Mi"), oldUID, h.clock.Add(-time.Hour)))
	p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	rebuilt := h.clock.Add(time.Minute)
	h.clock = h.clock.Add(2 * time.Minute)
	h.setSnap(takenAt(identified(deploySnap(2, "1Gi"), newUID, rebuilt), h.clock, false))
	tickAndSettle(h.svc)
	got := h.get(t, p.ID)
	if by := lastStep(got).TakenOver; lastCode(got) != model.PlanCodeTargetReplaced || by == nil || by.Kind != model.PlanTakenByReplaced || by.At != rebuilt.Format(time.RFC3339) {
		t.Errorf("%s %q %+v", got.Status, lastCode(got), by)
	}
}

// 归 Argo CD 管而认不准会不会改回（读不到应用、几个应用同名、应用这一轮没采到）→ 按归它管：没达标不改回去，也不自动执行；
// 人批准照常放行。对照：认得准、没开自动同步的照常改回去
func TestTakenOver_ArgoUnknownCountsAsManaged(t *testing.T) {
	tracked := func(s *cluster.ClusterSnapshot) *cluster.ClusterSnapshot {
		s.Deployments[0].Annotations = map[string]string{cluster.ArgoTrackingAnnotation: "data-dev:apps/Deployment:data/db"}
		return s
	}
	app := func(ns string) cluster.ArgoApp { return cluster.ArgoApp{Namespace: ns, Name: "data-dev"} }
	for name, tc := range map[string]struct {
		snap    func(s *cluster.ClusterSnapshot) *cluster.ClusterSnapshot
		managed bool
	}{
		"读不到应用": {tracked, true},
		"几个命名空间有同名的应用": {func(s *cluster.ClusterSnapshot) *cluster.ClusterSnapshot {
			s.ArgoApps = []cluster.ArgoApp{app("argocd"), app("team")}
			return tracked(s)
		}, true},
		"应用是沿用上一次的": {func(s *cluster.ClusterSnapshot) *cluster.ClusterSnapshot {
			s.ArgoApps = []cluster.ArgoApp{app("argocd")}
			s.StaleKinds = append(s.StaleKinds, cluster.StaleKind{Kind: cluster.StaleKindArgoApps})
			return tracked(s)
		}, true},
		"带实例标签、应用这一轮没采到": {func(s *cluster.ClusterSnapshot) *cluster.ClusterSnapshot {
			s.StaleKinds = append(s.StaleKinds, cluster.StaleKind{Kind: cluster.StaleKindArgoApps})
			s.Deployments[0].Labels = map[string]string{cluster.ArgoInstanceLabel: "data-dev"}
			return s
		}, true},
		"对照：认得准、没开自动同步": {func(s *cluster.ClusterSnapshot) *cluster.ClusterSnapshot {
			s.ArgoApps = []cluster.ArgoApp{app("argocd")}
			return tracked(s)
		}, false},
		"对照：带实例标签、采到了没有同名应用": {func(s *cluster.ClusterSnapshot) *cluster.ClusterSnapshot {
			s.Deployments[0].Labels = map[string]string{cluster.ArgoInstanceLabel: "my-release"}
			return s
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			h.setSnap(tc.snap(deploySnap(2, "512Mi")))
			h.autoReady(scaleAllowlist())
			p := h.propose(t, scaleChange(3))
			h.svc.wg.Wait()
			p = h.get(t, p.ID)
			if tc.managed != (p.Status == model.PlanProposed) || (tc.managed && gapNeeds(p.Gaps) != model.PlanNeedOwnerKnown) {
				t.Fatalf("自动执行：%s %s", p.Status, gapNeeds(p.Gaps))
			}
			if tc.managed {
				p = h.approveAndWait(t, p.ID)
			}
			if p.Status != model.PlanWatching {
				t.Fatalf("人批准照常放行：%s", p.Status)
			}
			sent := h.issued()
			h.clock = h.clock.Add(11 * time.Minute)
			h.setSnap(takenAt(withUIDs(tc.snap(hpasCollected(notMetAfterScale(h.clock)))), h.clock, false))
			tickAndSettle(h.svc)
			got := h.get(t, p.ID)
			if !tc.managed {
				if got.Status != model.PlanRolledBack || h.issued() != sent+1 {
					t.Errorf("照常改回去：%s %q", got.Status, lastCode(got))
				}
				return
			}
			by := lastStep(got).TakenOver
			if got.Status != model.PlanFailed || lastCode(got) != model.PlanCodeRollbackManaged || h.issued() != sent || by == nil || by.Kind != model.PlanTakenByArgoUnknown || by.By == "" {
				t.Errorf("不改回去、写明归谁：%s %q %+v", got.Status, lastCode(got), by)
			}
		})
	}
}
