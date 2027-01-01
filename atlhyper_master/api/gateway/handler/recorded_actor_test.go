package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/api/gateway/middleware"
)

// 方案的每一步是谁做的会给到模型与通知：没有名字的人交下去的是编号，不是邮箱；回给页面的才是邮箱
func TestPlans_RecordTheNumberNotTheEmail(t *testing.T) {
	for _, c := range []struct {
		step, body string
		do         func(h *PlansHandler) http.HandlerFunc
	}{
		{"批准", "", func(h *PlansHandler) http.HandlerFunc { return h.Approve }},
		{"先不做", "", func(h *PlansHandler) http.HandlerFunc { return h.Keep }},
		{"撤回", "", func(h *PlansHandler) http.HandlerFunc { return h.Withdraw }},
		{"核实", `{"outcome":"done","note":"看过了"}`, func(h *PlansHandler) http.HandlerFunc { return h.Verify }},
	} {
		plan := fullPlan()
		plan.ApprovedBy = "#7"
		f := &fakePlanner{plan: plan}
		req := httptest.NewRequest(http.MethodPost, "/api/v2/plans/p-1", strings.NewReader(c.body))
		req.SetPathValue("id", "p-1")
		req = req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: 7, Name: "lin@example.com", OutsideName: "#7", Level: middleware.RoleAdmin}))
		rec := httptest.NewRecorder()
		middleware.WithPeopleNames(pageNames{})(c.do(NewPlansHandler(f))).ServeHTTP(rec, req)
		if f.actor != "#7" {
			t.Errorf("%s：交下去的是 %q", c.step, f.actor)
		}
		if rec.Code == http.StatusOK && !strings.Contains(rec.Body.String(), `"approvedBy":"lin@example.com"`) {
			t.Errorf("%s：回给页面的 %s", c.step, rec.Body)
		}
	}
}

// 容量页「生成方案」、手动建的也一样
func TestPlans_CreatedByNumber(t *testing.T) {
	who := middleware.Principal{UserID: 7, Name: "lin@example.com", OutsideName: "#7", Level: middleware.RoleAdmin}
	serve := func(h http.HandlerFunc, req *http.Request) {
		h(httptest.NewRecorder(), req.WithContext(middleware.WithPrincipal(req.Context(), who)))
	}
	f := &fakeCapacity{}
	req := httptest.NewRequest(http.MethodPost, "/api/v2/capacity/rightsizing/shop/deployment/catalog/plan?cluster_id=c1", nil)
	for key, value := range map[string]string{"namespace": "shop", "kind": "deployment", "name": "catalog"} {
		req.SetPathValue(key, value)
	}
	if serve(NewCapacityHandler(f).ProposePlan, req); f.actor != "#7" {
		t.Errorf("容量页生成的：%q", f.actor)
	}
	p := &fakePlanner{plan: fullPlan()}
	body := `{"clusterId":"c1","change":{"kind":"restart","target":{"kind":"Deployment","namespace":"shop","name":"catalog"}}}`
	if serve(NewPlansHandler(p).Create, httptest.NewRequest(http.MethodPost, "/api/v2/plans", strings.NewReader(body))); p.actor != "#7" {
		t.Errorf("手动建的：%q", p.actor)
	}
}
