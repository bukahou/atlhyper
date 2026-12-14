package actions

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// takenAt 快照在 at 取的、这几类这一轮没采到：unavailable = 已留空（列表清空），否则沿用上一轮（列表照旧）
func takenAt(s *cluster.ClusterSnapshot, at time.Time, unavailable bool, kinds ...string) *cluster.ClusterSnapshot {
	s.FetchedAt = at
	for _, k := range kinds {
		s.StaleKinds = append(s.StaleKinds, cluster.StaleKind{Kind: k, Unavailable: unavailable, LastSuccessAt: at.Add(-time.Minute)})
		if unavailable {
			switch k {
			case cluster.StaleKindDeployments:
				s.Deployments = nil
			case cluster.StaleKindPods:
				s.Pods = nil
			case cluster.StaleKindReplicaSets:
				s.ReplicaSets = nil
			}
		}
	}
	return s
}

func (h *harness) issued() int {
	h.cmds.mu.Lock()
	defer h.cmds.mu.Unlock()
	return len(h.cmds.reqs)
}

// 对象那一类这一轮没采到（留空或沿用上一轮）：不记对象不在、不记滚动完成、不判达标 / 没达标、不下发改回去的指令
func TestPlan_WorkloadNotCollectedNoVerdict(t *testing.T) {
	for _, c := range []struct {
		name  string
		after time.Duration
		snap  func(at time.Time) *cluster.ClusterSnapshot
	}{
		{"留空：不记对象不在", 2 * time.Minute, func(at time.Time) *cluster.ClusterSnapshot {
			return takenAt(deploySnap(2, "1Gi"), at, true, cluster.StaleKindDeployments)
		}},
		{"沿用上一轮、副本都可用：不记滚动完成", 2 * time.Minute, func(at time.Time) *cluster.ClusterSnapshot {
			return takenAt(deploySnap(2, "1Gi"), at, false, cluster.StaleKindDeployments)
		}},
		{"期满、沿用的副本没全起来：不改回去", 11 * time.Minute, func(at time.Time) *cluster.ClusterSnapshot {
			return takenAt(deploySnap(1, "1Gi"), at, false, cluster.StaleKindDeployments)
		}},
		{"期满、沿用的副本都可用：不判达标", 11 * time.Minute, func(at time.Time) *cluster.ClusterSnapshot {
			return takenAt(deploySnap(2, "1Gi"), at, false, cluster.StaleKindDeployments)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
			before := h.issued()
			at := h.clock.Add(c.after)
			h.setSnap(c.snap(at))
			h.tickAt(at)
			got := h.get(t, p.ID)
			if got.Status != model.PlanWatching || countCode(got, model.PlanCodeRolloutDone) != 0 {
				t.Errorf("没采到不下结论：%s %q", got.Status, lastCode(got))
			}
			if h.issued() != before {
				t.Errorf("没采到不下发指令：多了 %d 条", h.issued()-before)
			}
		})
	}
}

// 数据恢复后照常判、只决策一次：没采到的几轮不动；采到后没达标 → 改回去一次；采到后达标 → 判达标一次
func TestPlan_DataBackDecidesOnce(t *testing.T) {
	for _, c := range []struct {
		name      string
		available int32
		status    string
		code      string
		commands  int
	}{
		{"采到后没达标：改回去一次", 1, model.PlanRolledBack, model.PlanCodeCriteriaNotMet, 1},
		{"采到后达标：判达标一次", 2, model.PlanSucceeded, model.PlanCodeCriteriaMet, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
			before := h.issued()
			t0 := h.clock
			for _, d := range []time.Duration{11 * time.Minute, 12 * time.Minute, 13 * time.Minute} {
				at := t0.Add(d)
				h.setSnap(takenAt(deploySnap(3-c.available, "1Gi"), at, false, cluster.StaleKindDeployments)) // 沿用的与真实相反
				h.tickAt(at)
			}
			if got := h.get(t, p.ID); got.Status != model.PlanWatching || h.issued() != before {
				t.Fatalf("没采到的几轮不动：%s %q，多了 %d 条指令", got.Status, lastCode(got), h.issued()-before)
			}
			at := t0.Add(14 * time.Minute)
			h.setSnap(takenAt(deploySnap(c.available, "1Gi"), at, false))
			h.tickAt(at)
			h.tickAt(at.Add(30 * time.Second))
			got := h.get(t, p.ID)
			if got.Status != c.status || countCode(got, c.code) != 1 {
				t.Errorf("采到后判一次：%s，%q 记了 %d 次", got.Status, c.code, countCode(got, c.code))
			}
			if h.issued()-before != c.commands {
				t.Errorf("指令多了 %d 条，要 %d", h.issued()-before, c.commands)
			}
		})
	}
}

// 阳性对照：这一轮真采到、清单里确实没有这个对象 → 对象不在（别的类没采到不挡）
func TestPlan_TargetMissingInCollectedList(t *testing.T) {
	h := newHarness(t)
	p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	at := h.clock.Add(2 * time.Minute)
	h.setSnap(takenAt(&cluster.ClusterSnapshot{}, at, true, "services", cluster.StaleKindStatefulSets, cluster.StaleKindPods))
	h.tickAt(at)
	if got := h.get(t, p.ID); got.Status != model.PlanFailed || lastCode(got) != model.PlanCodeTargetMissing {
		t.Errorf("采到了、对象不在：%s %q", got.Status, lastCode(got))
	}
}

// 阳性对照：不相干的类别没采到 → 照常判（没达标照样改回去、达标照样判达标）
func TestPlan_UnrelatedKindsNotCollectedStillJudged(t *testing.T) {
	unrelated := []string{"services", "configmaps", cluster.StaleKindStatefulSets, cluster.StaleKindDaemonSets, cluster.StaleKindHPAs}
	for _, c := range []struct {
		available int32
		status    string
		commands  int
	}{{1, model.PlanRolledBack, 1}, {2, model.PlanSucceeded, 0}} {
		h := newHarness(t)
		p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
		before := h.issued()
		at := h.clock.Add(11 * time.Minute)
		h.setSnap(takenAt(deploySnap(c.available, "1Gi"), at, false, unrelated...))
		h.tickAt(at)
		if got := h.get(t, p.ID); got.Status != c.status || h.issued()-before != c.commands {
			t.Errorf("可用 %d：%s %q，指令多了 %d 条", c.available, got.Status, lastCode(got), h.issued()-before)
		}
	}
}

// 要数容器结束记录的条件（重启、内存超限）：对象名下的 Pod 这一轮没采到（Pod 本身，或 Deployment 归属链经过的 ReplicaSet）→
// 不判（沿用的记录里有终止也不提前改回）；滚动完成只看对象那一类，照常记；Pod 采到后照常判
func TestPlan_OwnedPodsNotCollectedNoVerdict(t *testing.T) {
	for _, kind := range []string{cluster.StaleKindPods, cluster.StaleKindReplicaSets} {
		t.Run(kind, func(t *testing.T) {
			h := newHarness(t)
			p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
			before := h.issued()
			t0 := h.clock
			at := t0.Add(2 * time.Minute)
			h.setSnap(takenAt(deploySnap(2, "1Gi"), at, false, kind))
			h.tickAt(at)
			if got := h.get(t, p.ID); got.Status != model.PlanWatching || countCode(got, model.PlanCodeRolloutDone) != 1 {
				t.Fatalf("对象那一类采到了：滚动完成照常记：%s %+v", got.Status, got.Steps)
			}
			at = t0.Add(3 * time.Minute)
			h.setSnap(takenAt(withTermination(deploySnap(2, "1Gi"), t0.Add(150*time.Second)), at, false, kind))
			h.tickAt(at)
			at = t0.Add(11 * time.Minute)
			h.setSnap(takenAt(deploySnap(2, "1Gi"), at, false, kind))
			h.tickAt(at)
			if got := h.get(t, p.ID); got.Status != model.PlanWatching || h.issued() != before {
				t.Fatalf("Pod 没采到：不判：%s %q，多了 %d 条指令", got.Status, lastCode(got), h.issued()-before)
			}
			at = t0.Add(12 * time.Minute)
			h.setSnap(takenAt(withTermination(deploySnap(2, "1Gi"), t0.Add(150*time.Second)), at, false))
			h.tickAt(at)
			if got := h.get(t, p.ID); got.Status != model.PlanRolledBack || countCode(got, model.PlanCodeCriteriaNotMet) != 1 || h.issued()-before != 1 {
				t.Errorf("Pod 采到了、观察期内有容器被终止：改回去一次：%s %q，指令多了 %d 条", got.Status, lastCode(got), h.issued()-before)
			}
		})
	}
}

// 对象名下的 Pod 一直没采到：期间不判、不下发；过了宽限记 no_data；
// 阳性对照：可用副本只看对象那一类，期满时它没达标照常改回去（「没达标」不靠没采到的那条）
func TestPlan_OwnedPodsNotCollectedOnlyBlocksTheirCriteria(t *testing.T) {
	h := newHarness(t)
	p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	before := h.issued()
	t0 := h.clock
	for m := 1; m <= 21; m++ {
		at := t0.Add(time.Duration(m) * time.Minute)
		h.setSnap(takenAt(deploySnap(2, "1Gi"), at, true, cluster.StaleKindPods))
		h.tickAt(at)
		if h.issued() != before {
			t.Fatalf("第 %d 分钟：Pod 没采到不下发指令", m)
		}
	}
	if got := h.get(t, p.ID); got.Status != model.PlanFailed || lastCode(got) != model.PlanCodeNoData {
		t.Errorf("Pod 一直没采到：过了宽限记 no_data：%s %q", got.Status, lastCode(got))
	}

	h2 := newHarness(t)
	p2 := h2.approveAndWait(t, h2.propose(t, memChange("1Gi")).ID)
	at := h2.clock.Add(11 * time.Minute)
	h2.setSnap(takenAt(deploySnap(1, "1Gi"), at, true, cluster.StaleKindPods))
	h2.tickAt(at)
	if got := h2.get(t, p2.ID); got.Status != model.PlanRolledBack || countCode(got, model.PlanCodeCriteriaNotMet) != 1 {
		t.Errorf("可用副本没达标（对象那一类采到了）：照常改回去：%s %q", got.Status, lastCode(got))
	}
}

// 快照太旧（Agent 停推，旧快照还留在 Master 里）：不拿它判；过了宽限记 no_data、不改回；
// 阳性对照：没超过阈值的照常判
func TestPlan_OutdatedSnapshotNoVerdict(t *testing.T) {
	h := newHarness(t)
	p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	before := h.issued()
	t0 := h.clock
	h.setSnap(takenAt(deploySnap(1, "1Gi"), t0.Add(time.Minute), false)) // 之后不再更新
	h.tickAt(t0.Add(time.Minute))
	h.tickAt(t0.Add(11 * time.Minute))
	if got := h.get(t, p.ID); got.Status != model.PlanWatching || h.issued() != before {
		t.Fatalf("快照太旧：不判：%s %q，多了 %d 条指令", got.Status, lastCode(got), h.issued()-before)
	}
	h.tickAt(t0.Add(21 * time.Minute))
	if got := h.get(t, p.ID); got.Status != model.PlanFailed || lastCode(got) != model.PlanCodeNoData || h.issued() != before {
		t.Errorf("一直太旧：过了宽限记 no_data、不改回：%s %q，多了 %d 条指令", got.Status, lastCode(got), h.issued()-before)
	}

	h2 := newHarness(t)
	p2 := h2.approveAndWait(t, h2.propose(t, memChange("1Gi")).ID)
	at := h2.clock.Add(11 * time.Minute)
	h2.setSnap(takenAt(deploySnap(1, "1Gi"), at.Add(-cluster.SnapshotStaleAfter), false))
	h2.tickAt(at)
	if got := h2.get(t, p2.ID); got.Status != model.PlanRolledBack {
		t.Errorf("没超过阈值：照常判：%s %q", got.Status, lastCode(got))
	}
}

// 数据一直不够（对象那一类一直没采到）：期间指令数不变；过了宽限记 no_data 失败，没有改回去的指令、没进过改回去中
func TestPlan_NotCollectedPastGraceIsNoData(t *testing.T) {
	for _, unavailable := range []bool{false, true} {
		h := newHarness(t)
		p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
		before := h.issued()
		t0 := h.clock
		for m := 1; m <= 21; m++ {
			at := t0.Add(time.Duration(m) * time.Minute)
			h.setSnap(takenAt(deploySnap(1, "1Gi"), at, unavailable, cluster.StaleKindDeployments))
			h.tickAt(at)
			if h.issued() != before {
				t.Fatalf("留空=%v 第 %d 分钟：数据不够期间不下发指令", unavailable, m)
			}
		}
		got := h.get(t, p.ID)
		if got.Status != model.PlanFailed || lastCode(got) != model.PlanCodeNoData {
			t.Errorf("留空=%v：过了宽限记 no_data：%s %q", unavailable, got.Status, lastCode(got))
		}
		for _, st := range got.Steps {
			if st.Status == model.PlanRollingBack {
				t.Errorf("留空=%v：不应进改回去中：%+v", unavailable, got.Steps)
			}
		}
	}
}

// planInState 把观察中的方案直接改成 status（模拟重启前留下的「改回去中」「执行中」）
func (h *harness) planInState(t *testing.T, id, from, status string) {
	t.Helper()
	ctx := context.Background()
	row, _ := h.svc.repo.Get(ctx, id)
	row.Status, row.UpdatedAt = status, h.clock
	if ok, err := h.svc.repo.Transition(ctx, row, from, database.ActionPlanStep{At: h.clock, Status: status, Actor: actorSystem}); !ok || err != nil {
		t.Fatal(err)
	}
}

// 重启后接着改回去：对象那一类这一轮没采到、或快照太旧 → 不动（不记已改回、不记对象不在、不下发）；采到后照常改回去一次
func TestPlan_ResumedRollbackWaitsForCollectedData(t *testing.T) {
	for _, c := range []struct {
		name string
		snap func(at time.Time) *cluster.ClusterSnapshot
	}{
		{"沿用的是原值：不记已改回", func(at time.Time) *cluster.ClusterSnapshot {
			return takenAt(deploySnap(1, "512Mi"), at, false, cluster.StaleKindDeployments)
		}},
		{"沿用的是方案设的值：不下发", func(at time.Time) *cluster.ClusterSnapshot {
			return takenAt(deploySnap(1, "1Gi"), at, false, cluster.StaleKindDeployments)
		}},
		{"留空：不记对象不在", func(at time.Time) *cluster.ClusterSnapshot {
			return takenAt(deploySnap(1, "1Gi"), at, true, cluster.StaleKindDeployments)
		}},
		{"快照太旧：不下发", func(at time.Time) *cluster.ClusterSnapshot {
			return takenAt(deploySnap(1, "1Gi"), at.Add(-5*time.Minute), false)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
			h.planInState(t, p.ID, model.PlanWatching, model.PlanRollingBack)
			before := h.issued()
			at := h.clock.Add(time.Minute)
			h.setSnap(c.snap(at))
			h.tickAt(at)
			if got := h.get(t, p.ID); got.Status != model.PlanRollingBack || h.issued() != before {
				t.Fatalf("没采到：不动：%s %q，多了 %d 条指令", got.Status, lastCode(got), h.issued()-before)
			}
			at = at.Add(time.Minute)
			h.setSnap(takenAt(deploySnap(1, "1Gi"), at, false))
			h.tickAt(at)
			if got := h.get(t, p.ID); got.Status != model.PlanRolledBack || h.issued()-before != 1 {
				t.Errorf("采到了：改回去一次：%s %q，多了 %d 条指令", got.Status, lastCode(got), h.issued()-before)
			}
		})
	}
}

// 重启后接手「执行中」：对象那一类这一轮没采到、或快照太旧 → 不动（不重新下发、不记对象不在、不进观察）；采到后照常接手；
// 阳性对照：重启不看现值，没采到也照常进观察
func TestPlan_AdoptWaitsForCollectedData(t *testing.T) {
	for _, c := range []struct {
		name string
		snap func(at time.Time) *cluster.ClusterSnapshot
	}{
		{"沿用的是原值：不重新下发", func(at time.Time) *cluster.ClusterSnapshot {
			return takenAt(deploySnap(2, "512Mi"), at, false, cluster.StaleKindDeployments)
		}},
		{"沿用的是方案设的值：不进观察", func(at time.Time) *cluster.ClusterSnapshot {
			return takenAt(deploySnap(2, "1Gi"), at, false, cluster.StaleKindDeployments)
		}},
		{"留空：不记对象不在", func(at time.Time) *cluster.ClusterSnapshot {
			return takenAt(deploySnap(2, "512Mi"), at, true, cluster.StaleKindDeployments)
		}},
		{"快照太旧：不重新下发", func(at time.Time) *cluster.ClusterSnapshot {
			return takenAt(deploySnap(2, "512Mi"), at.Add(-5*time.Minute), false)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			p := h.propose(t, memChange("1Gi"))
			h.orphanExecuting(t, p.ID, command.StatusTimeout) // 上一条确定没执行：采到后才可以重发
			at := h.clock.Add(time.Minute)
			h.setSnap(c.snap(at))
			h.tickAt(at)
			if got := h.get(t, p.ID); got.Status != model.PlanExecuting || h.issued() != 0 {
				t.Fatalf("没采到：不动：%s %q，下发了 %d 条指令", got.Status, lastCode(got), h.issued())
			}
			at = at.Add(time.Minute)
			h.setSnap(takenAt(deploySnap(2, "512Mi"), at, false))
			h.tickAt(at)
			if got := h.get(t, p.ID); got.Status != model.PlanWatching || h.issued() != 1 {
				t.Errorf("采到了、还是原值：重新下发一次再观察：%s %q，下发了 %d 条指令", got.Status, lastCode(got), h.issued())
			}
		})
	}

	h := newHarness(t)
	p := h.propose(t, &model.PlanChange{Kind: model.ChangeRestart, Target: model.PlanTarget{Kind: "Deployment", Namespace: "data", Name: "db"}})
	h.planInState(t, p.ID, model.PlanProposed, model.PlanExecuting)
	at := h.clock.Add(time.Minute)
	h.setSnap(takenAt(deploySnap(2, "512Mi"), at, true, cluster.StaleKindDeployments))
	h.tickAt(at)
	if got := h.get(t, p.ID); got.Status != model.PlanWatching || lastCode(got) != model.PlanCodeResumed || h.issued() != 0 {
		t.Errorf("重启不看现值：照常进观察：%s %q，下发了 %d 条指令", got.Status, lastCode(got), h.issued())
	}
}
