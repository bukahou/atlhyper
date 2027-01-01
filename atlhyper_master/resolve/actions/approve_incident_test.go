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

// lastMomentRepo 核对都通过之后、写入批准之前插一段动作（事件恰好在这时变了）
type lastMomentRepo struct {
	database.ActionPlanRepository
	before func()
}

func (r *lastMomentRepo) run() {
	if hook := r.before; hook != nil {
		r.before = nil
		hook()
	}
}

func (r *lastMomentRepo) Transition(ctx context.Context, row *database.ActionPlan, from string, step database.ActionPlanStep) (bool, error) {
	if from == model.PlanProposed && step.Status == model.PlanExecuting {
		r.run()
	}
	return r.ActionPlanRepository.Transition(ctx, row, from, step)
}

func (r *lastMomentRepo) TransitionGuarded(ctx context.Context, row *database.ActionPlan, from string, step database.ActionPlanStep, guard database.ActionPlanGuard) (bool, error) {
	r.run()
	return r.ActionPlanRepository.TransitionGuarded(ctx, row, from, step, guard)
}

// realIncident 库里真有这起事件（状态 state），方案服务从库里读它
func (h *harness) realIncident(t *testing.T, id, state string) {
	t.Helper()
	if err := h.db.AIOpsIncident.CreateIncident(context.Background(), &database.AIOpsIncident{ID: id, ClusterID: "c1", State: state, Severity: "high",
		Subject: "data/deployment/db", StartedAt: h.clock.Add(-time.Hour), CreatedAt: h.clock.Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	h.svc.incidents = h.db.AIOpsIncident
}

func (h *harness) atLastMoment(hook func()) {
	h.svc.repo = &lastMomentRepo{ActionPlanRepository: h.db.ActionPlans, before: hook}
}

// 核对都通过之后、写入批准的那一刻事件恰好变了：不下发，明说为什么；方案能不能再批准看事件关没关
func TestApprove_IncidentMovedAtTheLastMoment(t *testing.T) {
	ctx := context.Background()
	for name, c := range map[string]struct {
		state   string // 核对时的状态
		move    func(h *harness) error
		wantErr error
		status  string
	}{
		"刚进恢复观察": {string(aiops.StateIncident), func(h *harness) error {
			return h.db.AIOpsIncident.UpdateState(ctx, "inc-1", string(aiops.StateRecovery))
		},
			model.ErrPlanIncidentRecovered, model.PlanProposed},
		"刚关闭": {string(aiops.StateIncident), func(h *harness) error {
			return h.db.AIOpsIncident.Resolve(ctx, "inc-1", h.clock, aiops.CloseReasonRecovered)
		}, model.ErrPlanExpired, model.PlanExpired},
		"恢复观察中批准，刚又复发": {string(aiops.StateRecovery), func(h *harness) error {
			return h.db.AIOpsIncident.RecordRecurrence(ctx, "inc-1", string(aiops.StateIncident), &database.AIOpsIncidentTimeline{IncidentID: "inc-1", Timestamp: h.clock, EventType: aiops.TimelineRecurrence, EntityKey: "data/deployment/db"})
		}, model.ErrPlanIncidentChanged, model.PlanProposed},
		"恢复过又复发，看着还是进行中": {string(aiops.StateIncident), func(h *harness) error {
			return h.db.AIOpsIncident.RecordRecurrence(ctx, "inc-1", string(aiops.StateIncident), &database.AIOpsIncidentTimeline{IncidentID: "inc-1", Timestamp: h.clock, EventType: aiops.TimelineRecurrence, EntityKey: "data/deployment/db"})
		}, model.ErrPlanIncidentChanged, model.PlanProposed},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			h.realIncident(t, "inc-1", c.state)
			p := h.propose(t, memChange("1Gi"))
			h.atLastMoment(func() {
				if err := c.move(h); err != nil {
					t.Error(err)
				}
			})
			_, err := h.svc.Approve(ctx, p.ID, model.PlanActor{Name: "alice"})
			h.svc.wg.Wait()
			if !errors.Is(err, c.wantErr) {
				t.Errorf("要明说为什么没执行（%v），得 %v", c.wantErr, err)
			}
			got := h.get(t, p.ID)
			if len(h.cmds.reqs) != 0 || got.Status != c.status || got.ApprovedBy != "" || got.ApprovalGaps != nil {
				t.Errorf("没有下发、方案%s、不留批准人与缺项：%d 条 %s %q %+v", c.status, len(h.cmds.reqs), got.Status, got.ApprovedBy, got.ApprovalGaps)
			}
		})
	}
}

// 对照：事件只是从预警升级成事件中、或严重度升高，仍需处理：照常执行。刚恢复被拦下的，看过之后再批准一次照常执行（人批准的规矩不变）
func TestApprove_IncidentStillNeedsHandling(t *testing.T) {
	ctx := context.Background()
	t.Run("升级", func(t *testing.T) {
		h := newHarness(t)
		h.realIncident(t, "inc-1", string(aiops.StateWarning))
		p := h.propose(t, memChange("1Gi"))
		h.atLastMoment(func() { _ = h.db.AIOpsIncident.UpdateState(ctx, "inc-1", string(aiops.StateIncident)) })
		if got := h.approveAndWait(t, p.ID); got.Status != model.PlanWatching || len(h.cmds.reqs) != 1 {
			t.Errorf("照常执行：%s %d", got.Status, len(h.cmds.reqs))
		}
	})
	t.Run("恢复后再批准一次", func(t *testing.T) {
		h := newHarness(t)
		h.realIncident(t, "inc-1", string(aiops.StateIncident))
		p := h.propose(t, memChange("1Gi"))
		h.atLastMoment(func() { _ = h.db.AIOpsIncident.UpdateState(ctx, "inc-1", string(aiops.StateRecovery)) })
		if _, err := h.svc.Approve(ctx, p.ID, model.PlanActor{Name: "alice"}); !errors.Is(err, model.ErrPlanIncidentRecovered) {
			t.Fatalf("第一次被拦下：%v", err)
		}
		got := h.approveAndWait(t, p.ID)
		if got.Status != model.PlanWatching || len(h.cmds.reqs) != 1 || !hasGap(got.ApprovalGaps, model.PlanNeedIncidentOpen) {
			t.Errorf("人看过再批准照常执行，记下事件已不需处理：%s %d %+v", got.Status, len(h.cmds.reqs), got.ApprovalGaps)
		}
	})
}

// 不是调查给的方案（没有报告可核对）挂在事件上时同样核对事件
func TestApprove_ProfileSuggestionAlsoChecksIncident(t *testing.T) {
	h := newHarness(t)
	h.realIncident(t, "inc-1", string(aiops.StateIncident))
	p, err := h.svc.create(context.Background(), &model.ActionPlan{ClusterID: "c1", IncidentID: "inc-1", Source: model.PlanSourceManual, Change: *memChange("1Gi")})
	if err != nil {
		t.Fatal(err)
	}
	h.atLastMoment(func() {
		_ = h.db.AIOpsIncident.UpdateState(context.Background(), "inc-1", string(aiops.StateRecovery))
	})
	if _, err := h.svc.Approve(context.Background(), p.ID, model.PlanActor{Name: "alice"}); !errors.Is(err, model.ErrPlanIncidentRecovered) || len(h.cmds.reqs) != 0 {
		t.Errorf("没有执行：%v %d", err, len(h.cmds.reqs))
	}
}

// 自动执行：那一刻事件刚恢复 → 不执行，方案留在待批准，审计写明缺「事件仍需处理」
func TestAuto_IncidentRecoveredAtTheLastMomentHeld(t *testing.T) {
	h := newHarness(t)
	h.realIncident(t, "inc-1", string(aiops.StateIncident))
	h.autoReady(scaleAllowlist())
	h.atLastMoment(func() {
		_ = h.db.AIOpsIncident.UpdateState(context.Background(), "inc-1", string(aiops.StateRecovery))
	})
	if err := h.svc.ProposeFromReport(context.Background(), "c1", "inc-1", 7, []model.InvestigationProposal{{Title: "重启", Change: restartChange()}}); err != nil {
		t.Fatal(err)
	}
	h.svc.wg.Wait()
	list, _ := plansIn(h.svc, context.Background(), "c1", "inc-1")
	if len(list) != 1 || list[0].Status != model.PlanProposed || len(h.cmds.reqs) != 0 {
		t.Fatalf("没执行、留在待批准：%+v 指令 %d", list, len(h.cmds.reqs))
	}
	if len(h.audit.logs) != 1 || h.audit.logs[0].Success || h.audit.logs[0].StatusCode != 409 || h.audit.logs[0].PlanGapsJSON != `[{"need":"incident_open","unverified":false}]` {
		t.Errorf("审计写明缺什么：%+v", h.audit.logs[0])
	}
}

func hasGap(gaps []model.PlanNeedGap, need string) bool {
	for _, g := range gaps {
		if g.Need == need {
			return true
		}
	}
	return false
}
