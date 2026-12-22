package tools

import (
	"context"
	"testing"

	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/model"
)

type onePlanList []*model.ActionPlan

func (p onePlanList) List(context.Context, string, string) ([]*model.ActionPlan, error) {
	return p, nil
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
