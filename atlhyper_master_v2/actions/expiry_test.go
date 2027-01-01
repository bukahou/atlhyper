package actions

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// 方案挂的事件：默认都还在进行；close 之后按「已关闭」返回（与库里关闭后的样子一致：恢复时刻、状态 stable）
type fakeIncidents struct {
	closed  map[string]bool
	started time.Time // 事件的开始时刻（零值 = 不关心）
	// states 没关的事件的状态（缺省 incident）；err 读事件出错
	states map[string]string
	err    error
}

func (f *fakeIncidents) GetByID(_ context.Context, id string) (*database.AIOpsIncident, error) {
	if f.err != nil {
		return nil, f.err
	}
	inc := &database.AIOpsIncident{ID: id, State: "incident", StartedAt: f.started}
	if st := f.states[id]; st != "" {
		inc.State = st
	}
	if f.closed[id] {
		at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
		inc.State, inc.ResolvedAt, inc.CloseReason = "stable", &at, "recovered"
	}
	return inc, nil
}

func (f *fakeIncidents) close(id string) {
	if f.closed == nil {
		f.closed = map[string]bool{}
	}
	f.closed[id] = true
}

// 事件关闭后，还没批准的方案在下一轮变成已过期（记录保留、写明原因）；已在观察的方案照常走完
func TestPlan_ExpiresWhenIncidentClosed(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	watching := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	pending := h.propose(t, &model.PlanChange{Kind: model.ChangeRestart, Target: model.PlanTarget{Kind: "Deployment", Namespace: "data", Name: "db"}})

	tickAndSettle(h.svc)
	if got, _ := h.svc.Get(ctx, pending.ID); got.Status != model.PlanProposed {
		t.Fatalf("事件还在进行：仍待批准，实际 %s", got.Status)
	}

	h.incidents.close("inc-1")
	tickAndSettle(h.svc)
	got, err := h.svc.Get(ctx, pending.ID)
	if err != nil || got.Status != model.PlanExpired || lastCode(got) != model.PlanCodeIncidentClosed {
		t.Fatalf("事件关了：待批准的方案变已过期，实际 %+v %v", got, err)
	}
	if w, _ := h.svc.Get(ctx, watching.ID); w.Status != model.PlanWatching {
		t.Errorf("已批准在观察的不动：%s", w.Status)
	}
	if _, err := h.svc.Approve(ctx, pending.ID, model.PlanActor{Name: "alice"}); !errors.Is(err, model.ErrPlanState) {
		t.Errorf("已过期的方案批准要拒绝：%v", err)
	}
}

// 批准时核对事件：已关闭（下一轮还没来得及标过期）也拒绝，当场标已过期，不下发指令
func TestPlan_ApproveChecksIncidentStillOpen(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	p := h.propose(t, memChange("1Gi"))
	h.incidents.close("inc-1")
	if _, err := h.svc.Approve(ctx, p.ID, model.PlanActor{Name: "alice"}); !errors.Is(err, model.ErrPlanExpired) {
		t.Fatalf("事件已关闭：批准要拒绝，实际 %v", err)
	}
	if len(h.cmds.reqs) != 0 {
		t.Errorf("不该下发指令：%d", len(h.cmds.reqs))
	}
	if got, _ := h.svc.Get(ctx, p.ID); got.Status != model.PlanExpired || lastCode(got) != model.PlanCodeIncidentClosed {
		t.Errorf("当场标已过期：%s %q", got.Status, lastCode(got))
	}
}

// 不挂在事件上的方案（容量页、手动建的）：7 天没人批准就过期（记录保留）；页面能看到到期时刻；期内照常能批
func TestPlan_DetachedProposalExpiresAfterSevenDays(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	created := h.clock
	p, err := h.svc.ProposeChange(ctx, "c1", model.PlanSourceCapacity, *memChange("768Mi"), "alice")
	if err != nil {
		t.Fatal(err)
	}
	if want := created.Add(7 * 24 * time.Hour).UTC().Format(time.RFC3339); p.ExpiresAt != want {
		t.Errorf("到期时刻：%q，应为 %q", p.ExpiresAt, want)
	}
	if attached := h.propose(t, scaleChange(3)); attached.ExpiresAt != "" {
		t.Errorf("挂在事件上的随事件作废，没有到期时刻：%q", attached.ExpiresAt)
	}

	h.clock = created.Add(7*24*time.Hour - time.Minute)
	tickAndSettle(h.svc)
	if got, _ := h.svc.Get(ctx, p.ID); got.Status != model.PlanProposed {
		t.Fatalf("还没满 7 天：%s", got.Status)
	}

	h.clock = created.Add(7 * 24 * time.Hour)
	if _, err := h.svc.Approve(ctx, p.ID, model.PlanActor{Name: "bob"}); !errors.Is(err, model.ErrPlanExpired) {
		t.Errorf("满 7 天再批准要拒绝：%v", err)
	}
	got, _ := h.svc.Get(ctx, p.ID)
	if got.Status != model.PlanExpired || lastCode(got) != model.PlanCodeNotApprovedInTime || got.ExpiresAt != "" {
		t.Errorf("过期且写明原因：%s %q %q", got.Status, lastCode(got), got.ExpiresAt)
	}
	if len(h.cmds.reqs) != 0 {
		t.Errorf("不该下发指令：%d", len(h.cmds.reqs))
	}
	// 过期了的不算「还没结束」：同一对象可以再建
	if again, err := h.svc.ProposeChange(ctx, "c1", model.PlanSourceCapacity, *memChange("768Mi"), "alice"); err != nil || again.ID == p.ID {
		t.Errorf("过期后可以再建：%+v %v", again, err)
	}
}

// 期满由观察循环标过期（没人去批准时）
func TestPlan_DetachedProposalExpiredByTick(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	p, err := h.svc.ProposeChange(ctx, "c1", model.PlanSourceManual, *scaleChange(3), "alice")
	if err != nil {
		t.Fatal(err)
	}
	h.clock = h.clock.Add(8 * 24 * time.Hour)
	tickAndSettle(h.svc)
	if got, _ := h.svc.Get(ctx, p.ID); got.Status != model.PlanExpired || lastCode(got) != model.PlanCodeNotApprovedInTime {
		t.Errorf("期满：%s %q", got.Status, lastCode(got))
	}
}

// 同一事件有了新的调查结论：更早报告里还待批准的方案作废（被新的调查取代）；新报告的、已批准在观察的不动
func TestPlan_SupersedeEarlierProposals(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	watching := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID) // 报告 7
	pending := h.propose(t, &model.PlanChange{Kind: model.ChangeRestart, Target: model.PlanTarget{Kind: "Deployment", Namespace: "data", Name: "db"}})
	h.clock = h.clock.Add(time.Second)
	if err := h.svc.ProposeFromReport(ctx, "c1", "inc-1", 8, []model.InvestigationProposal{
		{Title: "新的结论给的", Change: &model.PlanChange{Kind: model.ChangeRestart, Target: model.PlanTarget{Kind: "Deployment", Namespace: "data", Name: "web"}}},
	}); err != nil {
		t.Fatal(err)
	}
	list, _ := plansIn(h.svc, ctx, "c1", "inc-1")
	fresh := list[0]

	if err := h.svc.SupersedeProposals(ctx, "c1", "inc-1", 8); err != nil {
		t.Fatal(err)
	}
	if got, _ := h.svc.Get(ctx, pending.ID); got.Status != model.PlanExpired || lastCode(got) != model.PlanCodeSuperseded {
		t.Errorf("更早报告的待批准方案应作废（superseded）：%s %s", got.Status, lastCode(got))
	}
	if got, _ := h.svc.Get(ctx, fresh.ID); got.Status != model.PlanProposed {
		t.Errorf("新报告的方案不动：%s", got.Status)
	}
	if got, _ := h.svc.Get(ctx, watching.ID); got.Status != model.PlanWatching {
		t.Errorf("已批准在观察的不动：%s", got.Status)
	}
	// 别的事件的不动
	if err := h.svc.SupersedeProposals(ctx, "c1", "inc-other", 9); err != nil {
		t.Fatal(err)
	}
	if got, _ := h.svc.Get(ctx, fresh.ID); got.Status != model.PlanProposed {
		t.Errorf("别的事件的新结论不影响这里：%s", got.Status)
	}
}
