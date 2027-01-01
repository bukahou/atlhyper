package actions

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// Agent 写之前自己核对对象、不符拒绝时回报的失败类别：方案按它记说明代码（与主控自己核对出的同一套），
// 不笼统记成指令失败。对照：别的失败类别、旧版 Agent 不带类别照旧记指令失败
func TestPlan_AgentGuardCodes(t *testing.T) {
	for _, tc := range []struct {
		name, failCode, wantCode string
	}{
		{"对象已删掉重建", "target_replaced", "target_replaced"},
		{"对象的设定已被改过", "target_changed", "target_changed"},
		{"对照：其他失败", "failed", model.PlanCodeCommandFailed},
		{"对照：旧版 Agent 不带类别", "", model.PlanCodeCommandFailed},
	} {
		t.Run("执行/"+tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.cmds.fail, h.cmds.failCode = true, tc.failCode
			p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
			if p.Status != model.PlanFailed || lastCode(p) != tc.wantCode {
				t.Errorf("执行被 Agent 拒绝：%s %q，期望 failed / %s", p.Status, lastCode(p), tc.wantCode)
			}
		})
		t.Run("改回去/"+tc.name, func(t *testing.T) {
			h := newHarness(t)
			p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
			h.setSnap(deploySnap(1, "1Gi")) // 没达标：要改回 512Mi
			h.clock = h.clock.Add(11 * time.Minute)
			h.cmds.mu.Lock()
			h.cmds.fail, h.cmds.failCode = true, tc.failCode
			h.cmds.mu.Unlock()
			tickAndSettle(h.svc)
			wantStatus := model.PlanFailed
			if tc.wantCode == model.PlanCodeCommandFailed {
				wantStatus = model.PlanRollbackFailed
			}
			if got := h.get(t, p.ID); got.Status != wantStatus || lastCode(got) != tc.wantCode {
				t.Errorf("改回去被 Agent 拒绝：%s %q，期望 %s / %s", got.Status, lastCode(got), wantStatus, tc.wantCode)
			}
		})
	}
}

// 下发写指令时带上期望改的对象：UID 取方案记下的，generation 取下发前核对用的那份快照里的；
// 旧版 Agent 的快照什么都不带时不带期望（Agent 不核对，与改版前一样）
func TestPlan_IssueCarriesExpect(t *testing.T) {
	created := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	withGen := func(s *cluster.ClusterSnapshot, gen int64) *cluster.ClusterSnapshot {
		s.Deployments[0].Summary.Generation, s.Deployments[0].Status.ObservedGeneration = gen, gen
		return s
	}
	t.Run("执行：带方案的 UID 与批准时快照的 generation", func(t *testing.T) {
		h := newHarness(t)
		h.setSnap(withGen(identified(deploySnap(2, "512Mi"), uidOld, created), 3))
		p := h.propose(t, memChange("1Gi"))
		h.setSnap(withGen(identified(deploySnap(2, "512Mi"), uidOld, created), 4)) // 建方案之后设定又变过一次
		h.approveAndWait(t, p.ID)
		e := h.cmds.reqs[0].Expect
		if e == nil || e.UID != uidOld || e.Generation == nil || *e.Generation != 4 {
			t.Fatalf("期望：%+v", e)
		}
	})
	t.Run("改回去：generation 取改回去时的快照", func(t *testing.T) {
		h := newHarness(t)
		h.setSnap(withGen(identified(deploySnap(2, "512Mi"), uidOld, created), 3))
		p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
		h.setSnap(withGen(identified(deploySnap(1, "1Gi"), uidOld, created), 5)) // 没达标：要改回 512Mi
		h.clock = h.clock.Add(11 * time.Minute)
		tickAndSettle(h.svc)
		if got := h.get(t, p.ID); got.Status != model.PlanRolledBack {
			t.Fatalf("前置：改回去了：%s", got.Status)
		}
		h.cmds.mu.Lock()
		defer h.cmds.mu.Unlock()
		e := h.cmds.reqs[len(h.cmds.reqs)-1].Expect
		if e == nil || e.UID != uidOld || e.Generation == nil || *e.Generation != 5 {
			t.Fatalf("改回去的期望：%+v", e)
		}
	})
	t.Run("对照：旧版 Agent 的快照不带 UID 与 generation", func(t *testing.T) {
		h := newHarness(t)
		h.setSnap(identified(deploySnap(2, "512Mi"), "", created))
		h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
		if e := h.cmds.reqs[0].Expect; e != nil {
			t.Fatalf("什么都没有时不带期望：%+v", e)
		}
	})
	t.Run("改版前的方案没记 UID：取快照里的", func(t *testing.T) {
		h := newHarness(t)
		h.setSnap(withGen(identified(deploySnap(2, "512Mi"), uidOld, created), 2))
		p := h.propose(t, memChange("1Gi"))
		row, _ := h.svc.repo.Get(context.Background(), p.ID)
		plan, err := fromRow(row)
		if err != nil {
			t.Fatal(err)
		}
		plan.TargetUID = ""
		if e := expectOf(plan, h.snaps.snap); e == nil || e.UID != uidOld || *e.Generation != 2 {
			t.Fatalf("期望：%+v", e)
		}
	})
}

// 主控重启后接手：上一条在指令历史里记着失败、类别是 Agent 核对出的对象不符时，按核对的结论记（执行与改回去两侧）
func TestPlan_AdoptUsesAgentGuardCode(t *testing.T) {
	for _, tc := range []struct{ name, stored, wantCode string }{
		{"对象已删掉重建", `{"commandId":"cmd-prev","success":false,"code":"target_replaced"}`, model.PlanCodeTargetReplaced},
		{"设定被改过", `{"commandId":"cmd-prev","success":false,"code":"target_changed"}`, model.PlanCodeTargetChanged},
		{"对照：其他失败", `{"commandId":"cmd-prev","success":false,"code":"forbidden"}`, model.PlanCodeCommandFailed},
		{"对照：没能入队（没有结论）", "", model.PlanCodeCommandFailed},
	} {
		t.Run("执行/"+tc.name, func(t *testing.T) {
			h := newHarness(t)
			p := h.propose(t, scaleChange(3))
			records := h.orphanExecuting(t, p.ID, command.StatusFailed)
			records.rows[prevCmd].Result = tc.stored
			h.setSnap(takenAt(deploySnap(2, "512Mi"), h.clock, false))
			tickAndSettle(h.svc)
			h.svc.wg.Wait()
			if got := h.get(t, p.ID); got.Status != model.PlanFailed || lastCode(got) != tc.wantCode || h.issued() != 0 {
				t.Errorf("%s %q 下发 %d，期望 failed / %s", got.Status, lastCode(got), h.issued(), tc.wantCode)
			}
		})
		t.Run("改回去/"+tc.name, func(t *testing.T) {
			h := newHarness(t)
			p, rollbackCmd := h.interruptedRollback(t)
			records := &fakeRecords{}
			records.set(rollbackCmd, command.StatusFailed)
			records.rows[rollbackCmd].Result = tc.stored
			next, _ := h.restartedService(t, records)
			h.setSnap(takenAt(memSnap(1, "1Gi")(), h.clock, false))
			tickAndSettle(next)
			next.wg.Wait()
			got, err := next.Get(context.Background(), p.ID)
			if err != nil {
				t.Fatal(err)
			}
			wantStatus := model.PlanFailed // 对象不是期望的那一个：与主控自己核对出重建一样记失败
			if tc.wantCode == model.PlanCodeCommandFailed {
				wantStatus = model.PlanRollbackFailed
			}
			if got.Status != wantStatus || lastCode(got) != tc.wantCode {
				t.Errorf("%s %q，期望 %s / %s", got.Status, lastCode(got), wantStatus, tc.wantCode)
			}
		})
	}
}
