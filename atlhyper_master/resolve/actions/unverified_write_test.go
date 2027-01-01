package actions

import (
	"encoding/json"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/command"
)

// Agent 说「写没写上分不清」：不当成没执行（没记失败、没写「集群没有改动」），历史记结果未知，照常观察、不再下发。
// 对照：别的失败类别照旧记失败
func TestUnverifiedWrite_IsUnknownNotFailed(t *testing.T) {
	for code, want := range map[string]struct{ plan, step, history string }{
		command.CodeWriteUnverified: {model.PlanWatching, model.PlanCodeResultUnknown, command.StatusUnknown},
		command.CodeForbidden:       {model.PlanFailed, model.PlanCodeCommandFailed, command.StatusFailed},
	} {
		t.Run(code, func(t *testing.T) {
			l := newLinkHarness(t)
			p := l.approve(t, l.propose(t, memChange("1Gi")).ID)
			cmd := l.poll(t)
			if got := l.report(t, command.Result{CommandID: cmd.ID, Success: false, Error: "raw", Code: code}); got != 200 {
				t.Fatalf("回报：%d", got)
			}
			l.svc.wg.Wait()
			got := l.get(t, p.ID)
			if got.Status != want.plan || lastStep(got).Code != want.step {
				t.Errorf("方案：%s %+v", got.Status, lastStep(got))
			}
			row, mem := l.history(t, cmd.ID), ""
			if st, _ := l.bus.GetCommandStatus(cmd.ID); st != nil {
				mem = st.Status
			}
			if row.Status != want.history || mem != want.history || storedFailure(row.Result) != code {
				t.Errorf("历史 %s（%s），内存 %s，期望 %s", row.Status, row.Result, mem, want.history)
			}
			if again := l.poll(t); again != nil {
				t.Errorf("不再下发：%+v", again)
			}
		})
	}
}

// 改回去的那条写没写上分不清：不说「改回去也失败了」，留在改回去中，按现值与记下的指令号接着核对，不再下发
func TestUnverifiedWrite_RollbackStaysOpen(t *testing.T) {
	h := newHarness(t)
	p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	records := &fakeRecords{}
	h.svc.SetCommandRecords(records)
	h.cmds.fail, h.cmds.failCode = true, command.CodeWriteUnverified
	h.rollBackNow(t, p.ID)
	got := h.get(t, p.ID)
	if got.Status != model.PlanRollingBack {
		t.Fatalf("应留在改回去中：%s %+v", got.Status, lastStep(got))
	}
	sent := h.issued()
	records.set(lastStep(got).CommandID, command.StatusUnknown)
	tickAndSettle(h.svc) // 现值仍是方案设的值、结果未知：宽限期内不重发
	if h.issued() != sent || h.get(t, p.ID).Status != model.PlanRollingBack {
		t.Errorf("不该重发：%d → %d，%s", sent, h.issued(), h.get(t, p.ID).Status)
	}
	h.setSnap(takenAt(deploySnap(2, "512Mi"), h.clock, false)) // 快照跟上：原值已回来
	tickAndSettle(h.svc)
	if got := h.get(t, p.ID); got.Status != model.PlanRolledBack {
		t.Errorf("现值是原值：记已改回：%s", got.Status)
	}
}

// rollBackNow 观察期满、只有一个副本可用：没达标，这一轮改回去
func (h *harness) rollBackNow(t *testing.T, id string) {
	t.Helper()
	h.clock = h.clock.Add(11 * time.Minute)
	h.setSnap(takenAt(deploySnap(1, "1Gi"), h.clock, false))
	tickAndSettle(h.svc)
}

// storedFailure 历史里存的失败类别
func storedFailure(stored string) string {
	var r command.Result
	_ = json.Unmarshal([]byte(stored), &r)
	return r.Code
}
