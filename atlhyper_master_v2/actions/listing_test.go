package actions

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// endedOn 在事件 incidentID 上直接写 n 份已结束的方案（都比已有的新）
func (h *harness) endedOn(t *testing.T, incidentID, status string, n int) {
	t.Helper()
	for range n {
		h.clock = h.clock.Add(time.Second)
		p := h.proposeOn(t, incidentID, memChange("1Gi"))
		row, err := h.db.ActionPlans.Get(context.Background(), p.ID)
		if err != nil {
			t.Fatal(err)
		}
		row.Status = status
		if ok, err := h.db.ActionPlans.Transition(context.Background(), row, model.PlanProposed, database.ActionPlanStep{At: h.clock, Status: status, Actor: "alice"}); err != nil || !ok {
			t.Fatal(ok, err)
		}
	}
}

func (h *harness) proposeOn(t *testing.T, incidentID string, c *model.PlanChange) *model.ActionPlan {
	t.Helper()
	p, err := h.svc.create(context.Background(), &model.ActionPlan{ClusterID: "c1", IncidentID: incidentID, Source: model.PlanSourceInvestigation, ReportID: 7, Title: "调大内存", Change: *c})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// 待批准的最早、后面 120 份都已结束：没结束的仍在（排最前），已结束的只给要的几份、写明没列几份；有没有待批准的照样答得对
func TestListPlans_OpenAlwaysListedFinishedCapped(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	pending := h.proposeOn(t, "inc-1", memChange("768Mi"))
	h.endedOn(t, "inc-1", model.PlanKept, 120)
	got, err := h.svc.ListPlans(ctx, "c1", "inc-1", 10)
	if err != nil || len(got.Plans) != 11 || got.Plans[0].ID != pending.ID || got.FinishedOmitted != 110 {
		t.Fatalf("要 1 份没结束的 + 10 份最近结束的、另有 110 份没列：%d 份，没列 %d，%v", len(got.Plans), got.FinishedOmitted, err)
	}
	if !slices.IsSortedFunc(got.Plans[1:], func(a, b *model.ActionPlan) int { return -compareStamp(a.CreatedAt, b.CreatedAt) }) {
		t.Error("已结束的新的在前")
	}
	if has, err := h.svc.HasProposed(ctx, "c1", "inc-1"); err != nil || !has {
		t.Errorf("有待批准的：%v %v", has, err)
	}
	if has, err := h.svc.HasProposed(ctx, "c1", "inc-2"); err != nil || has {
		t.Errorf("别的事件没有：%v %v", has, err)
	}
}

func compareStamp(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// 某个来源没结束的方案按对象给编号：后面再多也不漏；已过期限、再提会另建的不算
func TestOpenByTarget(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	stale, err := h.svc.ProposeChange(ctx, "c1", model.PlanSourceCapacity, memChangeOf("orders", "768Mi"), "alice")
	if err != nil {
		t.Fatal(err)
	}
	h.clock = h.clock.Add(detachedApprovalWindow)
	first, err := h.svc.ProposeChange(ctx, "c1", model.PlanSourceCapacity, memChangeOf("checkout", "768Mi"), "alice")
	if err != nil {
		t.Fatal(err)
	}
	h.crowd(t, model.PlanSourceCapacity, 120)
	open, err := h.svc.OpenByTarget(ctx, "c1", model.PlanSourceCapacity)
	if err != nil || open["data/deployment/checkout"] != first.ID || len(open) != 121 {
		t.Errorf("checkout 的那一份与另 120 份：%d %q %v", len(open), open["data/deployment/checkout"], err)
	}
	if id, ok := open["data/deployment/orders"]; ok {
		t.Errorf("过了期限的 %s 再提会另建，不算已有：%s", stale.ID, id)
	}
	if open, _ := h.svc.OpenByTarget(ctx, "c1", model.PlanSourceManual); len(open) != 0 {
		t.Errorf("别的来源没有：%v", open)
	}
}

// leftBehind inc-1 的方案没达标、因为同一对象另开了 inc-2 而没有改回；返回它，inc-1、inc-2 都写进库里
func leftBehind(t *testing.T, h *harness) *model.ActionPlan {
	t.Helper()
	p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	h.clock = h.clock.Add(time.Minute)
	second := h.clock
	h.svc.SetIncidentRouting(IncidentRouting{Entities: reopened(h, dbKey)})
	h.svc.incidents = subjectIncidents{fakeIncidents: h.incidents, subject: dbKey, started: map[string]time.Time{"inc-2": second, "inc-3": second.Add(24 * time.Hour)}}
	h.setSnap(deploySnap(1, "1Gi"))
	h.tickAt(h.clock.Add(11 * time.Minute))
	got := h.get(t, p.ID)
	if lastCode(got) != model.PlanCodeIncidentReopened {
		t.Fatalf("前置：没改回，得 %s %q", got.Status, lastCode(got))
	}
	return got
}

// subjectIncidents 各起事件的主体都是 subject
type subjectIncidents struct {
	*fakeIncidents
	subject string
	started map[string]time.Time
}

func (f subjectIncidents) GetByID(ctx context.Context, id string) (*database.AIOpsIncident, error) {
	inc, err := f.fakeIncidents.GetByID(ctx, id)
	if inc != nil {
		inc.Subject, inc.StartedAt = f.subject, f.started[id]
	}
	return inc, err
}

// 上一起留下、没有改回的方案：另开的那一起看得到，写明是哪一起的；原来那一起、之后再开的、别的对象的都没有
func TestListPlans_LeftoverOfEarlierIncident(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	left := leftBehind(t, h)
	list := func(incidentID string) *model.PlanListing {
		t.Helper()
		out, err := h.svc.ListPlans(ctx, "c1", incidentID, 10)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	got := list("inc-2")
	if len(got.Plans) != 0 || len(got.Leftover) != 1 || got.Leftover[0].ID != left.ID || got.Leftover[0].IncidentID != "inc-1" || got.Leftover[0].ChangeGone {
		t.Fatalf("inc-2 看得到 inc-1 留下的那一份、改动还在：%+v", got)
	}
	if own := list("inc-1"); len(own.Plans) != 1 || len(own.Leftover) != 0 {
		t.Errorf("原来那一起是它自己的方案：%+v", own)
	}
	if later := list("inc-3"); len(later.Leftover) != 0 {
		t.Errorf("之后再开的那一起不是它留下的对象：%+v", later.Leftover)
	}
	h.setSnap(deploySnap(1, "2Gi")) // 有人又改过
	if got = list("inc-2"); len(got.Leftover) != 1 || !got.Leftover[0].ChangeGone {
		t.Errorf("后来又被改过的要标出来：%+v", got.Leftover)
	}
	h.svc.incidents = subjectIncidents{fakeIncidents: h.incidents, subject: "shop/deployment/checkout"}
	if other := list("inc-2"); len(other.Leftover) != 0 {
		t.Errorf("别的对象的事件没有：%+v", other.Leftover)
	}
}

// 读事件失败时整个查询失败，不当成没有留下的
func TestListPlans_IncidentUnread(t *testing.T) {
	h := newHarness(t)
	h.incidents.err = errors.New("库忙")
	if out, err := h.svc.ListPlans(context.Background(), "c1", "inc-1", 10); err == nil {
		t.Errorf("要返回错误：%+v", out)
	}
}

// 方案改的是工作负载、原来那起事件的主体是背后的服务：同一个服务另开的那一起也看得到（按原来那起事件的主体认）
func TestListPlans_LeftoverByIncidentSubject(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	const service = "shop/service/checkout"
	for _, inc := range []*database.AIOpsIncident{
		{ID: "inc-1", ClusterID: "c1", State: "incident", Severity: "high", Subject: service, StartedAt: h.clock.Add(-time.Hour), CreatedAt: h.clock},
		{ID: "inc-9", ClusterID: "c1", State: "incident", Severity: "high", Subject: "shop/service/cart", StartedAt: h.clock.Add(-time.Hour), CreatedAt: h.clock},
	} {
		if err := h.db.AIOpsIncident.CreateIncident(ctx, inc); err != nil {
			t.Fatal(err)
		}
	}
	left := leftBehind(t, h)
	for subject, want := range map[string]int{service: 1, "shop/service/cart": 0} {
		h.svc.incidents = subjectIncidents{fakeIncidents: h.incidents, subject: subject}
		got, err := h.svc.ListPlans(ctx, "c1", "inc-2", 10)
		if err != nil || len(got.Leftover) != want || (want == 1 && got.Leftover[0].ID != left.ID) {
			t.Errorf("主体 %s：要 %d 份，得 %+v %v", subject, want, got, err)
		}
	}
}
