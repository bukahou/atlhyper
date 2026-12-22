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

// interruptedRollback 内存上限 512Mi → 1Gi 的方案期满没达标，改回去的指令发出后主控停机（等结果被打断）：
// 方案留在改回去中。返回方案与那条改回指令的编号
func (h *harness) interruptedRollback(t *testing.T) (*model.ActionPlan, string) {
	t.Helper()
	p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	h.clock = h.clock.Add(11 * time.Minute)
	h.setSnap(takenAt(deploySnap(1, "1Gi"), h.clock, false))
	created := make(chan struct{}, 1)
	h.cmds.mu.Lock()
	h.cmds.block = true // 改回的指令发出后一直等结果
	h.cmds.onCreate = func() {
		select {
		case created <- struct{}{}:
		default:
		}
	}
	h.cmds.mu.Unlock()
	done := make(chan struct{})
	go func() { h.svc.tick(); close(done) }()
	<-created // 卡点：改回的指令已发出
	h.svc.Stop()
	<-done
	if got := h.get(t, p.ID); got.Status != model.PlanRollingBack {
		t.Fatalf("停机打断了改回去，留在改回去中：%s", got.Status)
	}
	return p, h.cmds.reqs[len(h.cmds.reqs)-1].CommandID
}

// restartedService 主控重启后的新进程：同一个库、新的指令通道，接上给定的指令历史
func (h *harness) restartedService(t *testing.T, records CommandRecords) (*PlanService, *fakeCmds) {
	t.Helper()
	cmds := &fakeCmds{}
	next := NewPlanService(h.svc.repo, cmds, h.snaps, h.incidents, h.policy, h.audit)
	next.now = func() time.Time { return h.clock }
	if records != nil {
		next.SetCommandRecords(records)
	}
	t.Cleanup(next.Stop)
	return next, cmds
}

func memSnap(available int32, limit string) func() *cluster.ClusterSnapshot {
	return func() *cluster.ClusterSnapshot { return deploySnap(available, limit) }
}

// 主控在等改回去的结果时重启：接手按「改回去中」那一步记的指令号查指令历史再决定，不只看现值
func TestPlan_ResumedRollbackChecksPreviousCommand(t *testing.T) {
	argoManaged := func() *cluster.ClusterSnapshot {
		s := argoSnap(true)
		s.Deployments[0].Template.Containers[0].Limits = map[string]string{"memory": "1Gi"}
		return s
	}
	for _, tc := range []struct {
		name     string
		prev     string // 那条改回指令在指令历史里的状态；空 = 查不到
		snap     func() *cluster.ClusterSnapshot
		wait     time.Duration
		wantStat string
		wantCode string
		wantSent int
	}{
		{"已回报成功、快照还没跟上：记已改回", command.StatusSuccess, memSnap(1, "1Gi"), 0, model.PlanRolledBack, "", 0},
		{"已回报失败：记改回去失败", command.StatusFailed, memSnap(1, "1Gi"), 0, model.PlanRollbackFailed, model.PlanCodeCommandFailed, 0},
		{"没被取走、仍是方案设的值：重发一次", command.StatusTimeout, memSnap(1, "1Gi"), 0, model.PlanRolledBack, "", 1},
		{"没被取走、已被改成第三个值：不重发", command.StatusTimeout, memSnap(1, "2Gi"), 0, model.PlanFailed, model.PlanCodeChangedElsewhere, 0},
		{"没被取走、已归自动纠偏的 Argo CD 管：不重发", command.StatusTimeout, argoManaged, 0, model.PlanFailed, model.PlanCodeResumeManaged, 0},
		{"结果未知、宽限期内：先不重发", command.StatusUnknown, memSnap(1, "1Gi"), time.Minute, model.PlanRollingBack, "", 0},
		{"结果未知、过了宽限期：等人看", command.StatusUnknown, memSnap(1, "1Gi"), 11 * time.Minute, model.PlanFailed, model.PlanCodeResumeUnverified, 0},
		{"现值已是原值：记已改回", command.StatusUnknown, memSnap(1, "512Mi"), 0, model.PlanRolledBack, "", 0},
		{"历史里查不到、现值已是原值：记已改回", "", memSnap(1, "512Mi"), 0, model.PlanRolledBack, "", 0},
		// 明确没执行的改回指令不凭现值正好是原值记成已改回：原值是别处改回的
		{"已回报失败、现值正好是原值：仍记改回去失败", command.StatusFailed, memSnap(1, "512Mi"), 0, model.PlanRollbackFailed, model.PlanCodeCommandFailed, 0},
		{"没被取走、现值正好是原值：记别处改过", command.StatusTimeout, memSnap(1, "512Mi"), 0, model.PlanFailed, model.PlanCodeChangedElsewhere, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			p, rollbackCmd := h.interruptedRollback(t)
			records := &fakeRecords{}
			if tc.prev != "" {
				records.set(rollbackCmd, tc.prev)
			}
			next, cmds := h.restartedService(t, records)
			h.clock = h.clock.Add(tc.wait)
			h.setSnap(takenAt(tc.snap(), h.clock, false))
			next.tick()
			next.wg.Wait()
			got, err := next.Get(context.Background(), p.ID)
			if err != nil {
				t.Fatal(err)
			}
			code := ""
			if got.Status != model.PlanRollingBack {
				code = lastCode(got)
			}
			if got.Status != tc.wantStat || code != tc.wantCode || len(cmds.reqs) != tc.wantSent {
				t.Errorf("%s %q 新发 %d 条（要 %s %q %d）", got.Status, code, len(cmds.reqs), tc.wantStat, tc.wantCode, tc.wantSent)
			}
			if tc.wantSent == 1 && cmds.reqs[0].CommandID == rollbackCmd {
				t.Errorf("重发用新的指令号：%q", cmds.reqs[0].CommandID)
			}
		})
	}
}

const intentCmd = "cmd-rollback"

// rollingBackWithIntent 把观察中的方案写成「改回去中」、那一步记了改回指令号 cmd-rollback（还没发出：指令历史里没有），接上空的指令历史
func (h *harness) rollingBackWithIntent(t *testing.T, id string) *fakeRecords {
	t.Helper()
	ctx := context.Background()
	row, err := h.svc.repo.Get(ctx, id)
	if err != nil || row == nil {
		t.Fatal(err)
	}
	row.Status, row.UpdatedAt = model.PlanRollingBack, h.clock
	if ok, err := h.svc.repo.Transition(ctx, row, model.PlanWatching, database.ActionPlanStep{At: h.clock, Status: model.PlanRollingBack, Actor: actorSystem, CommandID: intentCmd, Code: model.PlanCodeCriteriaNotMet}); !ok || err != nil {
		t.Fatal(err)
	}
	records := &fakeRecords{}
	h.svc.SetCommandRecords(records)
	return records
}

// 改回的指令号先记进「改回去中」那一步再下发：下发的、记已改回的都是这一个编号
func TestPlan_RollbackIntentRecordedBeforeIssue(t *testing.T) {
	h := newHarness(t)
	p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	h.clock = h.clock.Add(11 * time.Minute)
	h.setSnap(takenAt(deploySnap(1, "1Gi"), h.clock, false))
	h.svc.tick()
	got := h.get(t, p.ID)
	sent := h.cmds.reqs[len(h.cmds.reqs)-1].CommandID
	intent, _ := lastRollbackIntent(got)
	if got.Status != model.PlanRolledBack || intent != sent || got.Steps[len(got.Steps)-1].CommandID != sent {
		t.Errorf("%s 记下的 %q 发出的 %q 步骤 %+v", got.Status, intent, sent, got.Steps)
	}
}

// 记了改回指令号、指令历史里没有（没发出就停了）：用同一个编号发一次
func TestPlan_ResumedRollbackIntentNeverIssued(t *testing.T) {
	h := newHarness(t)
	p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	h.rollingBackWithIntent(t, p.ID)
	before := h.issued()
	h.clock = h.clock.Add(time.Minute)
	h.setSnap(takenAt(deploySnap(1, "1Gi"), h.clock, false))
	h.svc.tick()
	got := h.get(t, p.ID)
	if got.Status != model.PlanRolledBack || h.issued()-before != 1 || h.cmds.reqs[len(h.cmds.reqs)-1].CommandID != intentCmd {
		t.Errorf("%s 多了 %d 条", got.Status, h.issued()-before)
	}
}

// 改版前就已在「改回去中」、步骤里没有改回指令号的方案：查不了上一条改回的指令发没发过，现值仍是方案设的值时不重发；
// 宽限期内先等，过了记 resume_unverified；现值已是原值照常记已改回
func TestPlan_OldRollingBackWithoutCommandNotReissued(t *testing.T) {
	for _, tc := range []struct {
		name     string
		limit    string
		wait     time.Duration
		wantStat string
		wantCode string
	}{
		{"宽限期内：先等", "1Gi", time.Minute, model.PlanRollingBack, ""},
		{"过了宽限期：等人看", "1Gi", 11 * time.Minute, model.PlanFailed, model.PlanCodeResumeUnverified},
		{"现值已是原值：记已改回", "512Mi", time.Minute, model.PlanRolledBack, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
			h.planInState(t, p.ID, model.PlanWatching, model.PlanRollingBack) // 旧方案：这一步没有指令号
			h.svc.SetCommandRecords(&fakeRecords{})
			before := h.issued()
			h.clock = h.clock.Add(tc.wait)
			h.setSnap(takenAt(deploySnap(1, tc.limit), h.clock, false))
			h.svc.tick()
			got := h.get(t, p.ID)
			code := ""
			if got.Status != model.PlanRollingBack {
				code = lastCode(got)
			}
			if got.Status != tc.wantStat || code != tc.wantCode || h.issued() != before {
				t.Errorf("%s %q 多了 %d 条（要 %s %q 0）", got.Status, code, h.issued()-before, tc.wantStat, tc.wantCode)
			}
		})
	}
}
