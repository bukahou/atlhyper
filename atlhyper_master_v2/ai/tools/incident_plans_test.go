package tools

import (
	"context"
	"errors"
	"testing"

	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/model"
)

type onePlanList []*model.ActionPlan

func (p onePlanList) ListPlans(context.Context, string, string, int) (*model.PlanListing, error) {
	return &model.PlanListing{Plans: p}, nil
}

// get_incident 的方案带「动没动过对象」：只抓剖析的 succeeded 是抓到了，不是达标；与事件「按方案恢复」同一个判断。原有字段照旧
func TestIncidentPlans_ChangesTarget(t *testing.T) {
	f := newQuestionFixture()
	reg := toolkit.NewRegistry()
	reg.Register(incidentDetailTool(Deps{Incidents: fixturePages{f}, Plans: onePlanList{
		{ID: "p-capture", Status: model.PlanSucceeded, Change: model.PlanChange{Kind: model.ChangeCaptureProfile}},
		{ID: "p-restart", Status: model.PlanSucceeded, Change: model.PlanChange{Kind: model.ChangeRestart}},
		{ID: "p-unknown", Status: model.PlanSucceeded, Change: model.PlanChange{Kind: "from_newer_version"}},
	}}))
	onChatAndMCP(t, reg, "get_incident", `{"incident_id":"`+f.incidents[0].ID+`"}`, func(t *testing.T, got map[string]any) {
		for i, want := range []bool{false, true, false} {
			if pathOf(got, "plans", i, "changesTarget") != want || pathOf(got, "plans", i, "status") != model.PlanSucceeded {
				t.Errorf("第 %d 份方案：%v", i, pathOf(got, "plans", i))
			}
		}
	})
}

type planListing struct {
	listing  *model.PlanListing
	err      error
	finished int
}

func (p *planListing) ListPlans(_ context.Context, _, _ string, finished int) (*model.PlanListing, error) {
	p.finished = finished
	return p.listing, p.err
}

// 方案几项：没列的几份写明；上一起留下的带是哪一起的、还在不在；没读到时写明没读到，不给空数组
func TestIncidentPlans_OmittedLeftoverUnread(t *testing.T) {
	f := newQuestionFixture()
	plans := &planListing{listing: &model.PlanListing{Plans: []*model.ActionPlan{{ID: "p-now", Status: model.PlanProposed}}, FinishedOmitted: 4,
		Leftover: []*model.ActionPlan{{ID: "p-left", IncidentID: "inc-before", Status: model.PlanFailed, ChangeGone: true}}}}
	reg := toolkit.NewRegistry()
	reg.Register(incidentDetailTool(Deps{Incidents: fixturePages{f}, Plans: plans}))
	args := `{"incident_id":"` + f.incidents[0].ID + `"}`
	onChatAndMCP(t, reg, "get_incident", args, func(t *testing.T, got map[string]any) {
		if got["plansStatus"] != "ok" || got["plansFinishedOmitted"] != float64(4) || pathOf(got, "plans", 0, "id") != "p-now" || plans.finished != maxIncidentPlans {
			t.Errorf("没结束的、没列的几份：%v %v %v（要 %d 份）", got["plansStatus"], got["plansFinishedOmitted"], got["plans"], plans.finished)
		}
		if pathOf(got, "previousPlans", 0, "incidentId") != "inc-before" || pathOf(got, "previousPlans", 0, "changeGone") != true {
			t.Errorf("上一起留下的：%v", got["previousPlans"])
		}
	})
	plans.err = errors.New("库忙")
	onChatAndMCP(t, reg, "get_incident", args, func(t *testing.T, got map[string]any) {
		if got["plansStatus"] != "unavailable" || pathOf(got, "plans", "status") != "unavailable" {
			t.Errorf("没读到要写明：%v %v", got["plansStatus"], got["plans"])
		}
	})
}
