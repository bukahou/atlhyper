package actions

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// heldReasons 时间线上「没有自动执行」的几条：对象/原因
func heldReasons(t *testing.T, f *fakeTimeline) []string {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []string{}
	for _, r := range f.rows {
		if r.EventType != aiops.TimelinePlanAutoHeld {
			continue
		}
		var d aiops.PlanStepDetail
		if err := json.Unmarshal([]byte(r.Detail), &d); err != nil {
			t.Fatal(err)
		}
		out = append(out, r.EntityKey+"/"+d.Code+gapNeeds(d.Gaps))
	}
	return out
}

func restartOf(name string) *model.PlanChange {
	return &model.PlanChange{Kind: model.ChangeRestart, Target: model.PlanTarget{Kind: "Deployment", Namespace: "data", Name: name}}
}

// 白名单里的方案没有自动执行：不论为什么，原因都记进事件时间线；不发通知；再调查一次给出同样的方案、同样的原因时不重复记
func TestAutoHeld_ReasonsOnTimeline(t *testing.T) {
	const db, web = "data/deployment/db", "data/deployment/web"
	for name, tc := range map[string]struct {
		prepare   func(t *testing.T, h *harness)
		proposals []model.InvestigationProposal
		want      []string
	}{
		"名额用完": {nil, []model.InvestigationProposal{{Title: "a", Change: restartOf("db")}, {Title: "b", Change: restartOf("web")}},
			[]string{web + "/" + model.PlanHeldQuotaUsed}},
		"归 HPA 管": {func(_ *testing.T, h *harness) { h.setSnap(hpaSnap()) }, []model.InvestigationProposal{{Title: "a", Change: scaleChange(3)}},
			[]string{db + "/" + model.PlanHeldHPAManaged}},
		"归 Argo 管": {func(_ *testing.T, h *harness) { h.setSnap(argoSnap(true)) }, []model.InvestigationProposal{{Title: "a", Change: scaleChange(3)}},
			[]string{db + "/" + model.PlanHeldArgoManaged}},
		"同一对象正忙": {func(t *testing.T, h *harness) { h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID) }, []model.InvestigationProposal{{Title: "a", Change: restartOf("db")}},
			[]string{db + "/" + model.PlanHeldTargetBusy}},
		"对象不在": {nil, []model.InvestigationProposal{{Title: "a", Change: restartOf("web")}}, []string{web + "/" + model.PlanHeldTargetMissing}},
		"写库出错": {func(_ *testing.T, h *harness) { h.svc.repo = &brokenApprove{h.db.ActionPlans} }, []model.InvestigationProposal{{Title: "a", Change: restartOf("db")}},
			[]string{db + "/" + model.PlanHeldError}},
		"要的几项没齐": {func(_ *testing.T, h *harness) { h.incidents.close("inc-other") }, []model.InvestigationProposal{{Title: "a", Change: restartOf("db")}}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			if tc.prepare != nil {
				tc.prepare(t, h)
			}
			tl := h.withTimeline()
			policy := scaleAllowlist()
			reports := h.autoReady(policy)
			reports.byIncident["inc-1"] = []int64{7}
			if tc.want == nil { // 对照：报告没有依据 → 缺的几项，没有代码
				reports.findings[7] = ""
				tc.want = []string{db + "/" + model.PlanNeedEvidence}
			}
			sent := len(h.activity.kinds())
			for round := 0; round < 2; round++ {
				if err := h.svc.ProposeFromReport(context.Background(), "c1", "inc-1", 7, tc.proposals); err != nil {
					t.Fatal(err)
				}
				h.svc.wg.Wait()
				if round == 0 {
					if got := heldReasons(t, tl); !slices.Equal(got, tc.want) {
						t.Fatalf("记下原因：%v，期望 %v", got, tc.want)
					}
				}
			}
			got := heldReasons(t, tl)
			for i, g := range got {
				if slices.Index(got, g) != i {
					t.Errorf("同一个原因只记一条：%v", got)
				}
			}
			if name != "名额用完" && len(h.activity.kinds()) != sent {
				t.Errorf("不发通知：%v", h.activity.kinds())
			}
		})
	}
	for _, code := range model.PlanHeldReasons {
		if model.PlanHeldText(code, nil) == model.PlanHeldText("unknown", nil) {
			t.Errorf("%s 要有说法", code)
		}
	}
}

// 依据是恢复之前查的、又出问题后才补建的：白名单里的也不自己执行，留在待批准，原因记进时间线；同样的报告走平常那条路会执行（对照）
func TestProposeForApproval_NeverExecutesItself(t *testing.T) {
	proposals := []model.InvestigationProposal{{Title: "a", Change: restartOf("db")}}
	for _, forApproval := range []bool{true, false} {
		h := newHarness(t)
		tl := h.withTimeline()
		reports := h.autoReady(scaleAllowlist())
		reports.byIncident["inc-1"] = []int64{7}
		propose := h.svc.ProposeFromReport
		if forApproval {
			propose = h.svc.ProposeForApproval
		}
		if err := propose(context.Background(), "c1", "inc-1", 7, proposals); err != nil {
			t.Fatal(err)
		}
		h.svc.wg.Wait()
		list, err := plansIn(h.svc, context.Background(), "c1", "inc-1")
		if err != nil || len(list) != 1 {
			t.Fatalf("应建一条：%v %v", list, err)
		}
		held := heldReasons(t, tl)
		if forApproval {
			if len(h.cmds.reqs) != 0 || list[0].Status != model.PlanProposed || !slices.Equal(held, []string{"data/deployment/db/" + model.PlanHeldBeforeRecovery}) {
				t.Errorf("只留在待批准：下发 %d 条，%s，%v", len(h.cmds.reqs), list[0].Status, held)
			}
		} else if len(h.cmds.reqs) != 1 || len(held) != 0 {
			t.Errorf("对照：平常那条路会自己执行：下发 %d 条，%v", len(h.cmds.reqs), held)
		}
	}
}

// 第一条没执行成（对象不在），名额也算给了它：第二条说的是「名额给了另一条」，不说已经执行过一条
func TestAutoHeld_QuotaGoesToFirstEvenIfNotExecuted(t *testing.T) {
	h := newHarness(t)
	tl := h.withTimeline()
	reports := h.autoReady(scaleAllowlist())
	reports.byIncident["inc-1"] = []int64{7}
	if err := h.svc.ProposeFromReport(context.Background(), "c1", "inc-1", 7,
		[]model.InvestigationProposal{{Title: "a", Change: restartOf("web")}, {Title: "b", Change: restartOf("db")}}); err != nil {
		t.Fatal(err)
	}
	h.svc.wg.Wait()
	want := []string{"data/deployment/web/" + model.PlanHeldTargetMissing, "data/deployment/db/" + model.PlanHeldQuotaUsed}
	if got := heldReasons(t, tl); len(h.cmds.reqs) != 0 || !slices.Equal(got, want) {
		t.Errorf("一条都没下发、两条各写原因：%d 条，%v", len(h.cmds.reqs), got)
	}
	if text := model.PlanHeldText(model.PlanHeldQuotaUsed, nil); !strings.Contains(text, "给了另一条") || strings.Contains(text, "用掉") {
		t.Errorf("一条都没执行时不能说名额用掉了：%s", text)
	}
}

// brokenApprove 写批准那一条出错
type brokenApprove struct{ database.ActionPlanRepository }

func (brokenApprove) TransitionGuarded(context.Context, *database.ActionPlan, string, database.ActionPlanStep, database.ActionPlanGuard) (bool, error) {
	return false, errors.New("db down")
}
