package actions

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

const prevCmd = "cmd-prev"

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// orphanExecuting 把待批准的方案改成主控重启前留下的「执行中」：批准时记了原值（按 deploySnap(2, "512Mi")）、
// 那一步带指令号 cmd-prev；prevStatus 非空时指令历史里这条记为它（空 = 历史里没有）。返回接上的指令历史
func (h *harness) orphanExecuting(t *testing.T, id, prevStatus string) *fakeRecords {
	t.Helper()
	ctx := context.Background()
	row, err := h.svc.repo.Get(ctx, id)
	if err != nil || row == nil {
		t.Fatal(err)
	}
	p, err := fromRow(row)
	if err != nil {
		t.Fatal(err)
	}
	if before := beforeOf(deploySnap(2, "512Mi"), p.Change); before != nil {
		row.BeforeJSON, row.Reversible = mustJSON(t, before), true
	}
	row.Status, row.ApprovedBy, row.ApprovedAt, row.UpdatedAt = model.PlanExecuting, "alice", h.clock, h.clock
	if ok, err := h.svc.repo.Transition(ctx, row, model.PlanProposed, database.ActionPlanStep{At: h.clock, Status: model.PlanExecuting, Actor: "alice", CommandID: prevCmd}); !ok || err != nil {
		t.Fatal(err)
	}
	records := &fakeRecords{}
	if prevStatus != "" {
		records.set(prevCmd, prevStatus)
	}
	h.svc.SetCommandRecords(records)
	return records
}

// 主控重启后接手：先按方案上记的指令号核对上一条指令，再看托管与原值，决定进观察、重发还是停下等人看
func TestPlan_AdoptChecksPreviousCommand(t *testing.T) {
	for _, tc := range []struct {
		name      string
		prev      string // 上一条在指令历史里的状态；空 = 查不到
		lookupErr bool
		snap      func() *cluster.ClusterSnapshot
		wait      time.Duration // 接手时离上一次下发多久
		wantStat  string
		wantCode  string
		wantSent  int
	}{
		{"已回报成功：只恢复观察", command.StatusSuccess, false, func() *cluster.ClusterSnapshot { return deploySnap(2, "512Mi") }, 0, model.PlanWatching, model.PlanCodeResumed, 0},
		{"已回报失败：记失败", command.StatusFailed, false, func() *cluster.ClusterSnapshot { return deploySnap(2, "512Mi") }, 0, model.PlanFailed, model.PlanCodeCommandFailed, 0},
		// 重发要 HPA 一类这一轮采到了（判得了不归 HPA 管）；没采到的几种见 TestTakeover_ScaleNeedsHPAsCollected
		{"没被取走、还是原值：重发一次", command.StatusTimeout, false, func() *cluster.ClusterSnapshot {
			s := deploySnap(2, "512Mi")
			s.HPAs = []cluster.HorizontalPodAutoscaler{}
			return s
		}, 0, model.PlanWatching, "", 1},
		{"没被取走、已被改成第三个值：不重发", command.StatusTimeout, false, func() *cluster.ClusterSnapshot {
			s := deploySnap(2, "512Mi")
			six := int32(6)
			s.Deployments[0].Spec.Replicas = &six
			return s
		}, 0, model.PlanFailed, model.PlanCodeChangedElsewhere, 0},
		{"没被取走、已归 HPA 管：不重发", command.StatusTimeout, false, hpaSnap, 0, model.PlanFailed, model.PlanCodeResumeManaged, 0},
		{"结果未知、宽限期内：先不重发", command.StatusUnknown, false, func() *cluster.ClusterSnapshot { return deploySnap(2, "512Mi") }, time.Minute, model.PlanExecuting, "", 0},
		{"结果未知、过了宽限期：等人看", command.StatusUnknown, false, func() *cluster.ClusterSnapshot { return deploySnap(2, "512Mi") }, 11 * time.Minute, model.PlanFailed, model.PlanCodeResumeUnverified, 0},
		{"历史里查不到、过了宽限期：等人看", "", false, func() *cluster.ClusterSnapshot { return deploySnap(2, "512Mi") }, 11 * time.Minute, model.PlanFailed, model.PlanCodeResumeUnverified, 0},
		// 现值正好已是方案设的值（三个副本）：明确失败、没被取走的指令没改过东西，不当成它做成的；结果未知、查不到的仍按现值接着观察
		{"已回报失败、现值正好相符：记失败", command.StatusFailed, false, scaledToThree, 0, model.PlanFailed, model.PlanCodeCommandFailed, 0},
		{"没被取走、现值正好相符：记没送达、不重发", command.StatusTimeout, false, scaledToThree, 0, model.PlanFailed, model.PlanCodeNotDelivered, 0},
		{"结果未知、现值相符：接着观察", command.StatusUnknown, false, scaledToThree, 0, model.PlanWatching, model.PlanCodeResumed, 0},
		{"历史里查不到、现值相符：接着观察", "", false, scaledToThree, 0, model.PlanWatching, model.PlanCodeResumed, 0},
		{"查历史出错、现值相符：接着观察", command.StatusFailed, true, scaledToThree, 0, model.PlanWatching, model.PlanCodeResumed, 0},
		{"查历史出错、宽限期内：先不重发", command.StatusTimeout, true, func() *cluster.ClusterSnapshot { return deploySnap(2, "512Mi") }, time.Minute, model.PlanExecuting, "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			p := h.propose(t, scaleChange(3))
			records := h.orphanExecuting(t, p.ID, tc.prev)
			if tc.lookupErr {
				records.err = errors.New("指令历史读不出")
			}
			h.clock = h.clock.Add(tc.wait)
			h.setSnap(takenAt(tc.snap(), h.clock, false))
			tickAndSettle(h.svc)
			h.svc.wg.Wait()
			got := h.get(t, p.ID)
			code := ""
			if got.Status != model.PlanExecuting {
				code = lastCode(got)
			}
			if got.Status != tc.wantStat || code != tc.wantCode || h.issued() != tc.wantSent || h.svc.isRunning(p.ID) {
				t.Errorf("%s %q 下发 %d（要 %s %q %d），占着=%v", got.Status, code, h.issued(), tc.wantStat, tc.wantCode, tc.wantSent, h.svc.isRunning(p.ID))
			}
			if tc.wantSent == 1 {
				// 重发前先记一步「接着做」带上新的指令号：再重启时能查到这一次
				cmdID, _ := lastIssued(got)
				if cmdID == prevCmd || cmdID != h.cmds.reqs[0].CommandID {
					t.Errorf("重发的指令号先记进方案：%q vs %q", cmdID, h.cmds.reqs[0].CommandID)
				}
			}
		})
	}
}

// 重启方案的接手：上一条明确失败 / 没被取走的记失败；其余进观察（不重发）
func TestPlan_AdoptRestartByPreviousCommand(t *testing.T) {
	for _, tc := range []struct {
		prev     string
		wantStat string
		wantCode string
	}{
		{command.StatusFailed, model.PlanFailed, model.PlanCodeCommandFailed},
		{command.StatusTimeout, model.PlanFailed, model.PlanCodeNotDelivered},
		{command.StatusUnknown, model.PlanWatching, model.PlanCodeResumed},
		{command.StatusSuccess, model.PlanWatching, model.PlanCodeResumed},
	} {
		h := newHarness(t)
		p := h.propose(t, restartChange())
		h.orphanExecuting(t, p.ID, tc.prev)
		tickAndSettle(h.svc)
		h.svc.wg.Wait()
		if got := h.get(t, p.ID); got.Status != tc.wantStat || lastCode(got) != tc.wantCode || h.issued() != 0 {
			t.Errorf("%s：%s %q 下发 %d", tc.prev, got.Status, lastCode(got), h.issued())
		}
	}
}

// 指令已执行、结果写不进库，随后主控重启（本进程里的补写表没了）：新进程接手时按指令历史只恢复观察，不重发
func TestPlan_RestartAfterUnsavedResultDoesNotReissue(t *testing.T) {
	h := newHarness(t)
	p := h.propose(t, scaleChange(3))
	h.setSnap(takenAt(deploySnap(2, "512Mi"), h.clock, false)) // 快照还没反映改动
	base := h.svc.repo
	h.svc.repo = &settleFaultRepo{ActionPlanRepository: base, from: model.PlanExecuting, failures: 100}
	if _, err := h.svc.Approve(context.Background(), p.ID, model.PlanActor{Name: "alice"}); err != nil {
		t.Fatal(err)
	}
	h.svc.wg.Wait()
	h.svc.Stop()
	records := &fakeRecords{}
	records.set(h.cmds.reqs[0].CommandID, command.StatusSuccess) // Agent 回报的结果写进了指令历史
	next := NewPlanService(base, h.cmds, h.snaps, h.incidents, h.policy, h.audit)
	next.now = func() time.Time { return h.clock }
	next.SetCommandRecords(records)
	t.Cleanup(next.Stop)
	h.clock = h.clock.Add(30 * time.Second)
	h.setSnap(takenAt(deploySnap(2, "512Mi"), h.clock, false))
	tickAndSettle(next)
	next.wg.Wait()
	got, err := next.Get(context.Background(), p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != model.PlanWatching || lastCode(got) != model.PlanCodeResumed || h.issued() != 1 {
		t.Errorf("只恢复观察、不重发：%s %q 下发 %d", got.Status, lastCode(got), h.issued())
	}
}

// scaledToThree 对象已是三个副本（方案要设的值），HPA 一类采到了、没有 HPA
func scaledToThree() *cluster.ClusterSnapshot {
	s := deploySnap(2, "512Mi")
	three := int32(3)
	s.Deployments[0].Spec.Replicas = &three
	s.HPAs = []cluster.HorizontalPodAutoscaler{}
	return s
}
