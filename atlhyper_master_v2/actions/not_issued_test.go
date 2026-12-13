package actions

import (
	"fmt"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
)

// 批准后指令没能下发（如指令历史写不进）：方案记失败，说明是「没下发、集群没有改动」，不当成已下发去等结果
func TestPlan_ApproveNotIssued(t *testing.T) {
	h := newHarness(t)
	h.cmds.createErr = fmt.Errorf("%w: disk I/O error", model.ErrHistoryNotRecorded)
	p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	if p.Status != model.PlanFailed || lastCode(p) != model.PlanCodeNotIssued {
		t.Errorf("没下发：%s %q，期望 failed / %s", p.Status, lastCode(p), model.PlanCodeNotIssued)
	}
	if h.cmds.waited != 0 {
		t.Errorf("没下发的指令不应去等结果，等了 %d 次", h.cmds.waited)
	}
}

// 改回去的指令没能下发：记改回去失败，说明是「没下发」，不写成执行失败
func TestPlan_RollbackNotIssued(t *testing.T) {
	h := newHarness(t)
	p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	h.setSnap(deploySnap(1, "1Gi")) // 没达标：要改回 512Mi
	h.clock = h.clock.Add(11 * time.Minute)
	h.cmds.mu.Lock()
	h.cmds.createErr = fmt.Errorf("%w: disk I/O error", model.ErrHistoryNotRecorded)
	h.cmds.mu.Unlock()
	h.svc.tick()
	if got := h.get(t, p.ID); got.Status != model.PlanRollbackFailed || lastCode(got) != model.PlanCodeNotIssued {
		t.Errorf("改回去没下发：%s %q，期望 rollback_failed / %s", got.Status, lastCode(got), model.PlanCodeNotIssued)
	}
}
