package actions

import (
	"context"
	"fmt"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// memChangeOf 给名为 name 的工作负载改内存上限
func memChangeOf(name, limit string) model.PlanChange {
	c := *memChange(limit)
	c.Target.Name = name
	return c
}

// crowd 同一来源再建 n 份别的对象的方案（都比已有的新、都没结束）
func (h *harness) crowd(t *testing.T, source string, n int) {
	t.Helper()
	for i := range n {
		h.clock = h.clock.Add(time.Second)
		if _, err := h.svc.ProposeChange(context.Background(), "c1", source, memChangeOf(fmt.Sprintf("other-%03d", i), "1Gi"), "alice"); err != nil {
			t.Fatal(err)
		}
	}
}

func (h *harness) openOn(t *testing.T, source, key string) []*database.ActionPlan {
	t.Helper()
	rows, err := h.db.ActionPlans.List(context.Background(), database.ActionPlanQuery{ClusterID: "c1", Statuses: model.PlanOpenStatuses, Limit: 100000})
	if err != nil {
		t.Fatal(err)
	}
	var out []*database.ActionPlan
	for _, r := range rows {
		if r.Source == source && r.TargetKey == key {
			out = append(out, r)
		}
	}
	return out
}

// 同一对象已有没结束的方案、它之后又有 120 份别的：再提一次仍用那一份，不另建
func TestPropose_ReusesOpenPlanBehindManyNewer(t *testing.T) {
	h := newHarness(t)
	first, err := h.svc.ProposeChange(context.Background(), "c1", model.PlanSourceCapacity, memChangeOf("checkout", "768Mi"), "alice")
	if err != nil {
		t.Fatal(err)
	}
	h.crowd(t, model.PlanSourceCapacity, 120)
	again, err := h.svc.ProposeChange(context.Background(), "c1", model.PlanSourceCapacity, memChangeOf("checkout", "640Mi"), "bob")
	if err != nil || again.ID != first.ID {
		t.Errorf("要用原来那一份：%+v %v", again, err)
	}
	if open := h.openOn(t, model.PlanSourceCapacity, "data/deployment/checkout"); len(open) != 1 {
		t.Errorf("同一对象没结束的只能有一份，得 %d 份", len(open))
	}
}

// proposeInBetween 查过「有没有没结束的」之后、写入之前，另一次提议先写了进去（模拟并发点两下）
type proposeInBetween struct {
	database.ActionPlanRepository
	between func()
}

func (r *proposeInBetween) List(ctx context.Context, q database.ActionPlanQuery) ([]*database.ActionPlan, error) {
	rows, err := r.ActionPlanRepository.List(ctx, q)
	if f := r.between; f != nil {
		r.between = nil
		f()
	}
	return rows, err
}

func TestPropose_ConcurrentClicksKeepOnePlan(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	var winner *model.ActionPlan
	repo := &proposeInBetween{ActionPlanRepository: h.db.ActionPlans}
	h.svc.repo = repo
	repo.between = func() {
		var err error
		if winner, err = h.svc.ProposeChange(ctx, "c1", model.PlanSourceCapacity, memChangeOf("checkout", "768Mi"), "alice"); err != nil {
			t.Fatal(err)
		}
	}
	loser, err := h.svc.ProposeChange(ctx, "c1", model.PlanSourceCapacity, memChangeOf("checkout", "640Mi"), "bob")
	if err != nil || winner == nil || loser.ID != winner.ID {
		t.Errorf("两次点到的要是同一份：%+v %+v %v", winner, loser, err)
	}
	if open := h.openOn(t, model.PlanSourceCapacity, "data/deployment/checkout"); len(open) != 1 {
		t.Errorf("同一对象没结束的只能有一份，得 %d 份", len(open))
	}
	// 另一种来源的不受影响
	if other, err := h.svc.ProposeChange(ctx, "c1", model.PlanSourceManual, memChangeOf("checkout", "1Gi"), "bob"); err != nil || other.ID == winner.ID {
		t.Errorf("手动建的是另一份：%+v %v", other, err)
	}
}

// 调查更早给的方案，后面又有 120 份别的待批准：有了新结论照样作废；过了期限的旧方案也照样标掉
func TestPlans_OldProposalsBehindManyNewerStillExpire(t *testing.T) {
	h := newHarness(t)
	old := h.propose(t, memChange("1Gi"))
	h.svc.SetIncidentRouting(IncidentRouting{Reports: &fakeReports{byIncident: map[string][]int64{"inc-1": {7, 8}}}})
	stale, err := h.svc.ProposeChange(context.Background(), "c1", model.PlanSourceManual, memChangeOf("checkout", "768Mi"), "alice")
	if err != nil {
		t.Fatal(err)
	}
	h.clock = h.clock.Add(detachedApprovalWindow)
	h.crowd(t, model.PlanSourceManual, 120)
	if err := h.svc.SupersedeProposals(context.Background(), "c1", "inc-1", 8); err != nil {
		t.Fatal(err)
	}
	if got := h.get(t, old.ID); got.Status != model.PlanExpired || lastCode(got) != model.PlanCodeSuperseded {
		t.Errorf("有了新结论，旧方案作废：%s %q", got.Status, lastCode(got))
	}
	h.svc.expireStale(context.Background())
	if got := h.get(t, stale.ID); got.Status != model.PlanExpired || lastCode(got) != model.PlanCodeNotApprovedInTime {
		t.Errorf("过了期限的作废：%s %q", got.Status, lastCode(got))
	}
}

// plansIn 列出来的方案（已结束的最多 100 份）
func plansIn(s *PlanService, ctx context.Context, clusterID, incidentID string) ([]*model.ActionPlan, error) {
	out, err := s.ListPlans(ctx, clusterID, incidentID, 100)
	if err != nil {
		return nil, err
	}
	return out.Plans, nil
}
