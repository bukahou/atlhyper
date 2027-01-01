package actions

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// fakeTimeline 记下写进事件时间线的条目
type fakeTimeline struct {
	mu   sync.Mutex
	rows []*database.AIOpsIncidentTimeline
}

func (f *fakeTimeline) AddTimeline(_ context.Context, e *database.AIOpsIncidentTimeline) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rows = append(f.rows, e)
	return nil
}

func (f *fakeTimeline) GetTimeline(context.Context, string) ([]*database.AIOpsIncidentTimeline, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.rows), nil
}

// kinds 「类型/批准人/说明代码」一条一项
func (f *fakeTimeline) kinds(t *testing.T) []string {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []string{}
	for _, r := range f.rows {
		var d aiops.PlanStepDetail
		if err := json.Unmarshal([]byte(r.Detail), &d); err != nil {
			t.Fatalf("时间线详情不是结构化的：%q", r.Detail)
		}
		if r.IncidentID != "inc-1" || r.EntityKey != "data/deployment/db" || d.PlanID == "" || d.Change != model.ChangeSetResources {
			t.Errorf("时间线条目：%+v %+v", r, d)
		}
		out = append(out, r.EventType+"/"+d.Actor+"/"+d.Code)
	}
	return out
}

func (h *harness) withTimeline() *fakeTimeline {
	tl := &fakeTimeline{}
	h.svc.SetIncidentTimeline(tl)
	return tl
}

// 方案的批准、执行完成、达标写进事件时间线（批准那一条带批准人）
func TestPlan_StepsGoIntoIncidentTimeline(t *testing.T) {
	h := newHarness(t)
	tl := h.withTimeline()
	p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	h.setSnap(deploySnap(2, "1Gi"))
	h.clock = h.clock.Add(11 * time.Minute)
	tickAndSettle(h.svc)
	if got := h.get(t, p.ID); got.Status != model.PlanSucceeded {
		t.Fatalf("前置条件：达标，实际 %s", got.Status)
	}
	want := "plan_approved/alice/,plan_executed//,plan_succeeded//criteria_met"
	if got := strings.Join(tl.kinds(t), ","); got != want {
		t.Errorf("时间线：%s\nwant %s", got, want)
	}
}

// 没达标改回去：批准、执行完成、已改回（改回去的中间那一步不单记）
func TestPlan_RollbackGoesIntoIncidentTimeline(t *testing.T) {
	h := newHarness(t)
	tl := h.withTimeline()
	h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	h.setSnap(deploySnap(1, "1Gi"))
	h.clock = h.clock.Add(11 * time.Minute)
	tickAndSettle(h.svc)
	want := "plan_approved/alice/,plan_executed//,plan_rolled_back//"
	if got := strings.Join(tl.kinds(t), ","); got != want {
		t.Errorf("时间线：%s\nwant %s", got, want)
	}
}

// 下发失败：批准、执行失败（带原因）；不挂在事件上的方案不写时间线
func TestPlan_FailedAndDetachedTimeline(t *testing.T) {
	h := newHarness(t)
	tl := h.withTimeline()
	h.cmds.fail = true
	h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	want := "plan_approved/alice/,plan_failed//command_failed"
	if got := strings.Join(tl.kinds(t), ","); got != want {
		t.Errorf("时间线：%s\nwant %s", got, want)
	}

	h2 := newHarness(t)
	tl2 := h2.withTimeline()
	p, err := h2.svc.ProposeChange(context.Background(), "c1", model.PlanSourceCapacity, *memChange("768Mi"), "alice")
	if err != nil {
		t.Fatal(err)
	}
	h2.approveAndWait(t, p.ID)
	if len(tl2.rows) != 0 {
		t.Errorf("不挂在事件上的方案没有时间线可写：%+v", tl2.rows)
	}
}
