package actions

import (
	"context"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// 与对象相关的事件（主体是它，或成员里有它），按开始时间从新到旧
type fakeEntityIncidents struct {
	byKey map[string][]*database.AIOpsIncident
}

func (f *fakeEntityIncidents) ListByEntity(_ context.Context, _ string, entityKeys []string, _ time.Time) ([]*database.AIOpsIncident, error) {
	var out []*database.AIOpsIncident
	for _, k := range entityKeys {
		out = append(out, f.byKey[k]...)
	}
	return out, nil
}

// 一起事件的调查报告：角色缺省是深度分析；findings 是各份报告的结构化结论（没给的是旧的文字报告）
type fakeReports struct {
	byIncident map[string][]int64
	roles      map[int64]string
	findings   map[int64]string
	err        error // 读报告出错
}

func (f *fakeReports) report(id int64, incidentID string) *database.AIReport {
	role := f.roles[id]
	if role == "" {
		role = aiops.InvestigationRoleAnalysis
	}
	return &database.AIReport{ID: id, IncidentID: incidentID, Role: role, Findings: f.findings[id]}
}

func (f *fakeReports) ListByIncident(_ context.Context, incidentID string) ([]*database.AIReport, error) {
	if f.err != nil {
		return nil, f.err
	}
	out := []*database.AIReport{}
	for _, id := range f.byIncident[incidentID] {
		out = append(out, f.report(id, incidentID))
	}
	return out, nil
}

func (f *fakeReports) GetByID(_ context.Context, id int64) (*database.AIReport, error) {
	if f.err != nil {
		return nil, f.err
	}
	for incidentID, ids := range f.byIncident {
		if slices.Contains(ids, id) {
			return f.report(id, incidentID), nil
		}
	}
	return nil, nil
}

func stsRestart(name string) *model.PlanChange {
	return &model.PlanChange{Kind: model.ChangeRestart, Target: model.PlanTarget{Kind: "StatefulSet", Namespace: "data", Name: name}}
}

// 调查给的方案按改动的对象挂到它自己那起进行中（或恢复观察中）的事件；对象没有自己的事件时挂调查所在的事件
func TestPlan_AttachedToObjectsOwnIncident(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	resolved := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	h.svc.SetIncidentRouting(IncidentRouting{Entities: &fakeEntityIncidents{byKey: map[string][]*database.AIOpsIncident{
		"data/statefulset/cache": {
			{ID: "inc-cache-new", Subject: "data/statefulset/cache", State: "recovery"},
			{ID: "inc-cache-old", Subject: "data/statefulset/cache", State: "incident"},
		},
		"data/statefulset/closed":  {{ID: "inc-closed", Subject: "data/statefulset/closed", State: "stable", ResolvedAt: &resolved}},
		"data/statefulset/planned": {{ID: "inc-planned", Subject: "data/statefulset/planned", State: "incident", ExpectedKind: "rollout"}},
		"data/statefulset/member":  {{ID: "inc-svc", Subject: "data/service/member", State: "incident"}},
	}}})
	if err := h.svc.ProposeFromReport(ctx, "c1", "inc-1", 7, []model.InvestigationProposal{
		{Title: "有自己的事件（恢复观察中）", Change: stsRestart("cache")},
		{Title: "自己的事件已关闭", Change: stsRestart("closed")},
		{Title: "只是别的事件的成员", Change: stsRestart("member")},
		{Title: "自己那起是计划内的中断", Change: stsRestart("planned")},
		{Title: "没有自己的事件", Change: memChange("1Gi")},
	}); err != nil {
		t.Fatal(err)
	}
	all, err := plansIn(h.svc, ctx, "c1", "")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, p := range all {
		got[p.Title] = p.IncidentID
	}
	want := map[string]string{
		"有自己的事件（恢复观察中）": "inc-cache-new",
		"自己的事件已关闭":      "inc-1",
		"只是别的事件的成员":     "inc-1",
		"没有自己的事件":       "inc-1",
		"自己那起是计划内的中断":   "inc-1",
	}
	for title, w := range want {
		if got[title] != w {
			t.Errorf("%s：挂在 %q，want %q", title, got[title], w)
		}
	}
}

// 新的调查结论作废这起事件的调查更早给的、还待批准的方案 —— 包括按对象挂到别的事件上的；别的事件的调查给的不动
func TestPlan_SupersedeFollowsReportsNotAttachment(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.svc.SetIncidentRouting(IncidentRouting{
		Entities: &fakeEntityIncidents{byKey: map[string][]*database.AIOpsIncident{
			"data/statefulset/cache": {{ID: "inc-cache", Subject: "data/statefulset/cache", State: "incident"}},
		}},
		Reports: &fakeReports{byIncident: map[string][]int64{"inc-1": {7, 8}, "inc-cache": {20}}},
	})
	if err := h.svc.ProposeFromReport(ctx, "c1", "inc-1", 7, []model.InvestigationProposal{{Title: "inc-1 的调查给、挂到 cache", Change: stsRestart("cache")}}); err != nil {
		t.Fatal(err)
	}
	h.clock = h.clock.Add(time.Second)
	if err := h.svc.ProposeFromReport(ctx, "c1", "inc-cache", 20, []model.InvestigationProposal{{Title: "cache 自己的调查给的", Change: &model.PlanChange{Kind: model.ChangeRestart, Target: model.PlanTarget{Kind: "Deployment", Namespace: "data", Name: "web"}}}}); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.SupersedeProposals(ctx, "c1", "inc-1", 8); err != nil {
		t.Fatal(err)
	}
	list, _ := plansIn(h.svc, ctx, "c1", "")
	status := map[string]string{}
	for _, p := range list {
		status[p.Title] = p.Status + "/" + lastCode(p)
	}
	if status["inc-1 的调查给、挂到 cache"] != model.PlanExpired+"/"+model.PlanCodeSuperseded {
		t.Errorf("inc-1 的新结论作废它更早给的（挂在别的事件上也算）：%v", status)
	}
	if status["cache 自己的调查给的"] != model.PlanProposed+"/" {
		t.Errorf("别的事件的调查给的不动：%v", status)
	}
}
