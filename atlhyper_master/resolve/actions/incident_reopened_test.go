package actions

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// listedIncidents 与对象相关的事件（查到的都给，挑哪几起由调用方定）
type listedIncidents struct {
	rows []*database.AIOpsIncident
	err  error
}

func (f *listedIncidents) ListByEntity(context.Context, string, []string, time.Time) ([]*database.AIOpsIncident, error) {
	return f.rows, f.err
}

// reopened 方案挂的 inc-1 已关闭，同一对象又另开了 inc-2（subject 是它的主体）
func reopened(h *harness, subject string, change ...func(*database.AIOpsIncident)) *listedIncidents {
	h.incidents.close("inc-1")
	next := &database.AIOpsIncident{ID: "inc-2", ClusterID: "c1", State: string(aiops.StateIncident), Subject: subject, StartedAt: h.clock, PreviousIncidentID: "inc-1"}
	for _, f := range change {
		f(next)
	}
	ended := h.clock
	return &listedIncidents{rows: []*database.AIOpsIncident{next,
		{ID: "inc-1", ClusterID: "c1", State: string(aiops.StateStable), Subject: "data/deployment/db", ResolvedAt: &ended}}}
}

const dbKey = "data/deployment/db"

// 原来的事件已关闭、同一对象另开了一起：旧事件上的方案继续看完，没达标也不自动改回（会动到新事件正在看的对象），写明原因
func TestPlan_IncidentReopenedDoesNotRollBack(t *testing.T) {
	h := newHarness(t)
	p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	h.svc.SetIncidentRouting(IncidentRouting{Entities: reopened(h, dbKey)})
	h.setSnap(deploySnap(1, "1Gi"))
	issued := len(h.cmds.reqs)
	h.tickAt(h.clock.Add(5 * time.Minute))
	if got := h.get(t, p.ID); got.Status != model.PlanWatching {
		t.Fatalf("没到期继续看：%s", got.Status)
	}
	h.tickAt(h.clock.Add(6 * time.Minute))
	got := h.get(t, p.ID)
	if got.Status != model.PlanFailed || lastCode(got) != model.PlanCodeIncidentReopened || len(h.cmds.reqs) != issued {
		t.Fatalf("没达标、不改回、写明原因：%s %q 多下发 %d", got.Status, lastCode(got), len(h.cmds.reqs)-issued)
	}
	if u := unmetOf(got); len(u) != 1 || u[0].Metric != model.CriterionAvailable {
		t.Errorf("照样写清哪条没达标：%+v", u)
	}
	if countPrefix(h.activity.kinds(), "plan_failed/"+model.PlanCodeIncidentReopened) != 1 {
		t.Errorf("要人看，发通知：%v", h.activity.kinds())
	}
}

// 另开了一起，但看完是达标的：照常记达标
func TestPlan_IncidentReopenedStillConcludesMet(t *testing.T) {
	h := newHarness(t)
	p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	h.svc.SetIncidentRouting(IncidentRouting{Entities: reopened(h, dbKey)})
	h.setSnap(deploySnap(2, "1Gi"))
	h.tickAt(h.clock.Add(11 * time.Minute))
	if got := h.get(t, p.ID); got.Status != model.PlanSucceeded {
		t.Errorf("继续看完、达标：%s %q", got.Status, lastCode(got))
	}
}

// 对照：不算「另开了一起」的几种照旧改回去；查不出来时先不改回，等下一轮
func TestPlan_NotReopenedStillRollsBack(t *testing.T) {
	for name, c := range map[string]struct {
		arrange func(h *harness)
		want    string
	}{
		"原来的事件还没关": {func(h *harness) {
			rows := reopened(h, dbKey)
			h.incidents.closed = nil
			h.svc.SetIncidentRouting(IncidentRouting{Entities: rows})
		}, model.PlanRolledBack},
		"另开的那一起也关了": {func(h *harness) {
			h.svc.SetIncidentRouting(IncidentRouting{Entities: reopened(h, dbKey, func(i *database.AIOpsIncident) { at := h.clock; i.ResolvedAt = &at })})
		}, model.PlanRolledBack},
		"另开的是别的对象的": {func(h *harness) {
			h.svc.SetIncidentRouting(IncidentRouting{Entities: reopened(h, "shop/deployment/checkout")})
		}, model.PlanRolledBack},
		"另开的是计划内的中断": {func(h *harness) {
			h.svc.SetIncidentRouting(IncidentRouting{Entities: reopened(h, dbKey, func(i *database.AIOpsIncident) { i.ExpectedKind = aiops.ExpectedKindRollout })})
		}, model.PlanRolledBack},
		"没有另开": {func(h *harness) {
			h.incidents.close("inc-1")
			h.svc.SetIncidentRouting(IncidentRouting{Entities: &listedIncidents{}})
		}, model.PlanRolledBack},
		"查事件出错": {func(h *harness) {
			h.incidents.close("inc-1")
			h.svc.SetIncidentRouting(IncidentRouting{Entities: &listedIncidents{err: errors.New("库忙")}})
		}, model.PlanWatching},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
			c.arrange(h)
			h.setSnap(deploySnap(1, "1Gi"))
			h.tickAt(h.clock.Add(11 * time.Minute))
			if got := h.get(t, p.ID); got.Status != c.want {
				t.Errorf("要 %s，得 %s %q", c.want, got.Status, lastCode(got))
			}
		})
	}
}

// 主控重启后接着改回去：那条改回的指令确定没发过，这时已另开了一起 → 不再发
func TestPlan_ResumedRollbackHeldWhenReopened(t *testing.T) {
	h := newHarness(t)
	p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	h.rollingBackWithIntent(t, p.ID)
	h.svc.SetIncidentRouting(IncidentRouting{Entities: reopened(h, dbKey)})
	h.setSnap(deploySnap(1, "1Gi"))
	issued := len(h.cmds.reqs)
	h.tickAt(h.clock.Add(time.Minute))
	if got := h.get(t, p.ID); got.Status != model.PlanFailed || lastCode(got) != model.PlanCodeIncidentReopened || len(h.cmds.reqs) != issued {
		t.Errorf("不再下发改回：%s %q 多下发 %d", got.Status, lastCode(got), len(h.cmds.reqs)-issued)
	}
}
