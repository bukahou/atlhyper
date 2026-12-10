package actions

import (
	"context"
	"fmt"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/mq"
	modelv3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

func (h *harness) setSnap(s *cluster.ClusterSnapshot) {
	h.snaps.mu.Lock()
	h.snaps.snap = s
	h.snaps.mu.Unlock()
}

func (h *harness) get(t *testing.T, id string) *model.ActionPlan {
	t.Helper()
	p, err := h.svc.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func lastCode(p *model.ActionPlan) string { return p.Steps[len(p.Steps)-1].Code }

// withTermination 在 deploySnap 上加一个属于这个 Deployment 的 Pod，容器在 at 被终止过
func withTermination(s *cluster.ClusterSnapshot, at time.Time) *cluster.ClusterSnapshot {
	s.ReplicaSets = []cluster.ReplicaSet{{CommonMeta: modelv3.CommonMeta{Name: "db-7f", Namespace: "data", OwnerKind: "Deployment", OwnerName: "db"}}}
	s.Pods = []cluster.Pod{{Summary: cluster.PodSummary{Name: "db-7f-a", Namespace: "data", OwnerKind: "ReplicaSet", OwnerName: "db-7f"},
		Containers: []cluster.PodContainerDetail{{Name: "postgres", LastTerminationTime: at.UTC().Format(time.RFC3339)}}}}
	return s
}

// 停机取消了执行：不记失败，留在执行中给重启后接着处理
func TestPlan_ShutdownLeavesExecuting(t *testing.T) {
	h := newHarness(t)
	h.cmds.block = true
	p := h.propose(t, memChange("1Gi"))
	if _, err := h.svc.Approve(context.Background(), p.ID, model.PlanActor{Name: "alice"}); err != nil {
		t.Fatal(err)
	}
	h.svc.Stop()
	if got := h.get(t, p.ID); got.Status != model.PlanExecuting {
		t.Errorf("停机中断应留在执行中：%s %q", got.Status, lastCode(got))
	}
}

// 重启后没人接着跑的「执行中」：看对象现值决定
func TestPlan_OrphanExecutingByCurrentValue(t *testing.T) {
	cases := []struct {
		name     string
		change   *model.PlanChange
		snap     *cluster.ClusterSnapshot
		wantCode string
		reissued bool
	}{
		{"已经是目标值：进观察", memChange("1Gi"), deploySnap(2, "1Gi"), model.PlanCodeResumed, false},
		{"还是原值：重新下发再观察", memChange("1Gi"), deploySnap(2, "512Mi"), "", true},
		{"重启不能重复：进观察", &model.PlanChange{Kind: model.ChangeRestart, Target: model.PlanTarget{Kind: "Deployment", Namespace: "data", Name: "db"}}, deploySnap(2, "512Mi"), model.PlanCodeResumed, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			p := h.propose(t, c.change)
			row, _ := h.svc.repo.Get(context.Background(), p.ID)
			row.Status, row.UpdatedAt = model.PlanExecuting, h.clock
			if ok, err := h.svc.repo.Transition(context.Background(), row, model.PlanProposed, database.ActionPlanStep{At: h.clock, Status: model.PlanExecuting, Actor: "alice"}); !ok || err != nil {
				t.Fatal(err)
			}
			h.setSnap(c.snap)
			h.svc.tick()
			h.svc.wg.Wait()
			got := h.get(t, p.ID)
			if got.Status != model.PlanWatching || lastCode(got) != c.wantCode {
				t.Errorf("状态 %s 码 %q", got.Status, lastCode(got))
			}
			if reissued := len(h.cmds.reqs) > 0; reissued != c.reissued {
				t.Errorf("重新下发：%v", reissued)
			}
		})
	}
}

// 指令到时限没被取走（已撤回）：失败、什么都没改；取走了结果没回来：照常观察
func TestPlan_WaitTimeoutTwoWays(t *testing.T) {
	for _, c := range []struct {
		err        error
		wantStatus string
		wantCode   string
	}{
		{fmt.Errorf("wait: %w", mq.ErrNotDelivered), model.PlanFailed, model.PlanCodeNotDelivered},
		{fmt.Errorf("wait: %w", mq.ErrWaitTimeout), model.PlanWatching, model.PlanCodeResultUnknown},
	} {
		h := newHarness(t)
		h.cmds.err = c.err
		got := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
		if got.Status != c.wantStatus || lastCode(got) != c.wantCode {
			t.Errorf("%v：%s %q", c.err, got.Status, lastCode(got))
		}
	}
}

// 观察期内对象被别处改过：不改回去，记失败等人看
func TestPlan_RollbackSkippedWhenChangedElsewhere(t *testing.T) {
	h := newHarness(t)
	p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	h.setSnap(deploySnap(1, "2Gi")) // 没达标，且内存上限被别处改成了 2Gi
	issued := len(h.cmds.reqs)
	h.clock = h.clock.Add(11 * time.Minute)
	h.svc.tick()
	got := h.get(t, p.ID)
	if got.Status != model.PlanFailed || lastCode(got) != model.PlanCodeChangedElsewhere {
		t.Errorf("被别处改过：%s %q", got.Status, lastCode(got))
	}
	if len(h.cmds.reqs) != issued {
		t.Errorf("不应下发改回去的指令：%+v", h.cmds.reqs[issued:])
	}
}

// 观察期内容器被终止：不等期满，提前判没达标并改回去
func TestPlan_RestartsFailEarly(t *testing.T) {
	h := newHarness(t)
	p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	h.clock = h.clock.Add(2 * time.Minute)
	h.setSnap(withTermination(deploySnap(2, "1Gi"), h.clock.Add(-30*time.Second)))
	h.svc.tick()
	if got := h.get(t, p.ID); got.Status != model.PlanRolledBack {
		t.Errorf("容器被终止应提前改回去：%s %q", got.Status, lastCode(got))
	}
}

// 期满时快照读不到（如 Master 刚重启）：不判，顺延；一直没有才记 no_data（不改回）
func TestPlan_NoSnapshotDefersJudgement(t *testing.T) {
	h := newHarness(t)
	p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	h.setSnap(nil)
	h.clock = h.clock.Add(11 * time.Minute)
	h.svc.tick()
	if got := h.get(t, p.ID); got.Status != model.PlanWatching {
		t.Fatalf("没快照时不判：%s", got.Status)
	}
	h.setSnap(deploySnap(2, "1Gi"))
	h.svc.tick()
	if got := h.get(t, p.ID); got.Status != model.PlanSucceeded {
		t.Errorf("快照到了照常判：%s", got.Status)
	}

	h2 := newHarness(t)
	p2 := h2.approveAndWait(t, h2.propose(t, memChange("1Gi")).ID)
	h2.setSnap(nil)
	h2.clock = h2.clock.Add(25 * time.Minute)
	h2.svc.tick()
	if got := h2.get(t, p2.ID); got.Status != model.PlanFailed || lastCode(got) != model.PlanCodeNoData {
		t.Errorf("一直没快照：%s %q", got.Status, lastCode(got))
	}
}

// 对象不在了：失败，不改回
func TestPlan_TargetMissing(t *testing.T) {
	h := newHarness(t)
	p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	h.setSnap(&cluster.ClusterSnapshot{})
	h.clock = h.clock.Add(11 * time.Minute)
	h.svc.tick()
	if got := h.get(t, p.ID); got.Status != model.PlanFailed || lastCode(got) != model.PlanCodeTargetMissing {
		t.Errorf("对象不在：%s %q", got.Status, lastCode(got))
	}
}

var _ = command.ActionScale

// 批准：先把指令编号记进「执行中」那一步再入队；指令带着批准的人与方案编号
func TestPlan_ApproveRecordsCommandAndApprover(t *testing.T) {
	h := newHarness(t)
	p := h.propose(t, memChange("1Gi"))
	got, err := h.svc.Approve(context.Background(), p.ID, model.PlanActor{UserID: 9, Name: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	h.svc.wg.Wait()
	req := h.cmds.reqs[0]
	if req.UserID != 9 || req.Issuer != "plan:"+p.ID || req.CommandID == "" {
		t.Errorf("指令：UserID %d Issuer %q CommandID %q", req.UserID, req.Issuer, req.CommandID)
	}
	var stepCmd string
	for _, st := range got.Steps {
		if st.Status == model.PlanExecuting {
			stepCmd = st.CommandID
		}
	}
	if stepCmd != req.CommandID {
		t.Errorf("执行中那一步的指令编号 %q，下发的 %q", stepCmd, req.CommandID)
	}
}

// 改资源后新 Pod 起不来（滚动更新卡住，旧 Pod 还在、仍可用）：不能算「副本全部可用」，期满判没达标并改回去
func TestPlan_StuckRolloutIsNotMet(t *testing.T) {
	h := newHarness(t)
	p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	stuck := deploySnap(2, "1Gi")
	stuck.Deployments[0].Summary.Updated = 1     // 新模板只起了一个
	stuck.Deployments[0].Summary.Unavailable = 1 // 那个起不来
	h.setSnap(stuck)
	h.clock = h.clock.Add(11 * time.Minute)
	h.svc.tick()
	if got := h.get(t, p.ID); got.Status == model.PlanSucceeded {
		t.Errorf("滚动更新卡住不应算达标：%s %q", got.Status, lastCode(got))
	}
}

// 观察期满条件都满足，但改动已被别处改回（如 Argo 按 git 同步回去）：不能判达标，记被别处改过
func TestPlan_MetButRevertedElsewhere(t *testing.T) {
	h := newHarness(t)
	p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	h.setSnap(deploySnap(2, "512Mi")) // 副本全好，但内存上限又回到了 512Mi
	h.clock = h.clock.Add(11 * time.Minute)
	h.svc.tick()
	if got := h.get(t, p.ID); got.Status != model.PlanFailed || lastCode(got) != model.PlanCodeChangedElsewhere {
		t.Errorf("改动已不在：%s %q", got.Status, lastCode(got))
	}
}

// 改回去的指令已下发、Agent 已执行，Master 正在等结果时停机：重启后对象现值就是原值——记已改回，不按「被别处改过」记失败，也不再下发一次
func TestPlan_RollbackInterruptedAfterAgentApplied(t *testing.T) {
	h := newHarness(t)
	p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	h.setSnap(deploySnap(1, "1Gi")) // 没达标：要改回 512Mi
	h.clock = h.clock.Add(11 * time.Minute)
	h.cmds.mu.Lock()
	h.cmds.block = true // 改回去的指令发出后一直等结果
	issued := len(h.cmds.reqs)
	h.cmds.mu.Unlock()
	done := make(chan struct{})
	go func() { h.svc.tick(); close(done) }()
	for {
		h.cmds.mu.Lock()
		n := len(h.cmds.reqs)
		h.cmds.mu.Unlock()
		if n > issued {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	h.svc.Stop() // 停机：等结果被打断
	<-done
	if got := h.get(t, p.ID); got.Status != model.PlanRollingBack {
		t.Fatalf("停机打断了改回去，留在改回去中：%s", got.Status)
	}

	// 重启：Agent 已把内存上限改回 512Mi
	restarted := NewPlanService(h.svc.repo, &fakeCmds{}, h.snaps, h.incidents, h.policy, h.audit)
	restarted.now = func() time.Time { return h.clock.Add(time.Minute) }
	t.Cleanup(restarted.Stop)
	h.setSnap(deploySnap(1, "512Mi"))
	restarted.tick()
	got, err := restarted.Get(context.Background(), p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != model.PlanRolledBack {
		t.Errorf("现值已是原值：记已改回，实际 %s %q", got.Status, lastCode(got))
	}
}
