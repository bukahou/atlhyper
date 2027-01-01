package aiops

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// expectedQuery 按 expected 筛固定的一份列表，并记下每次的条件
type expectedQuery struct {
	stubIncidentQuery
	asked []aiops.IncidentQueryOpts
}

func (q *expectedQuery) GetAIOpsIncidents(_ context.Context, opts aiops.IncidentQueryOpts) ([]*aiops.Incident, int, error) {
	q.asked = append(q.asked, opts)
	var out []*aiops.Incident
	for _, inc := range q.incidents {
		if opts.Expected == "" || (opts.Expected == aiops.ExpectedOnly) == inc.IsExpected() {
			out = append(out, inc)
		}
	}
	return out, len(out), nil
}

// 访客（不带令牌）看列表：不给 expected 时原样都列；计划内的带哪一种、叫什么、到什么时候；别的值拒绝
func TestIncidentList_Expected(t *testing.T) {
	until := time.Date(2026, 1, 5, 3, 10, 0, 0, time.UTC)
	q := &expectedQuery{stubIncidentQuery: stubIncidentQuery{incidents: []*aiops.Incident{
		{ID: "normal", State: aiops.StateIncident},
		{ID: "planned", State: aiops.StateIncident, Expected: &aiops.IncidentExpected{Kind: aiops.ExpectedKindRollout, Ref: "shop/deployment/web@7", Label: "web", Until: until}},
	}}}
	h := NewAIOpsIncidentHandler(q)
	get := func(query string) (int, struct {
		Data  []map[string]any `json:"data"`
		Total int              `json:"total"`
	}) {
		t.Helper()
		var body struct {
			Data  []map[string]any `json:"data"`
			Total int              `json:"total"`
		}
		rec := httptest.NewRecorder()
		h.List(rec, httptest.NewRequest(http.MethodGet, "/api/v2/aiops/incidents?cluster_id=c1"+query, nil))
		if rec.Code == http.StatusOK {
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
		}
		return rec.Code, body
	}
	for query, want := range map[string][]string{
		"": {"normal", "planned"}, "&expected=all": {"normal", "planned"}, "&expected=exclude": {"normal"}, "&expected=only": {"planned"}, "&expected=exclude&phase=active&offset=1&limit=1": {"normal"},
	} {
		q.asked = nil
		code, body := get(query)
		if code != http.StatusOK || len(body.Data) != len(want) || body.Data[0]["id"] != want[0] || body.Total != len(want) {
			t.Errorf("%q：%d %+v，要 %v", query, code, body, want)
		}
	}
	if code, _ := get("&expected=yes"); code != http.StatusBadRequest {
		t.Errorf("别的值要拒绝：%d", code)
	}
	_, body := get("&expected=only")
	x, _ := body.Data[0]["expected"].(map[string]any)
	if windowID, given := x["windowId"]; len(x) != 6 || x["kind"] != "rollout" || x["label"] != "web" || x["labelHidden"] != false || x["until"] != "2026-01-05T03:10:00Z" || x["overdueAt"] != nil || !given || windowID != nil {
		t.Errorf("访客看得到这六项、没有别的；发布的工作负载名照给：%+v", x)
	}
}

// 计划内的中断收成几行随列表给；时段的名字与编号只给能管通知设置的人
func TestIncidentList_PlannedRepeats(t *testing.T) {
	windowID, typical := int64(7), int64(120)
	q := &stubIncidentQuery{planned: []aiops.PlannedRepeat{{Expected: aiops.IncidentExpected{Kind: aiops.ExpectedKindWindow, Label: "每周重启路由器", WindowID: &windowID}, IncidentID: "inc-1", Times: 4, Objects: 22, TypicalSeconds: &typical}}}
	list := func(level int) map[string]any {
		body := listAs(t, q, level, "")
		return body["plannedRepeats"].([]any)[0].(map[string]any)["expected"].(map[string]any)
	}
	if x := list(middleware.RoleOperator); x["label"] != "每周重启路由器" || x["windowId"] != 7.0 {
		t.Errorf("2 级：%+v", x)
	}
	if x := list(middleware.RoleViewer); x["label"] != "" || x["labelHidden"] != true || x["windowId"] != nil {
		t.Errorf("1 级拿不到时段的名字与编号：%+v", x)
	}
	if q.planned[0].Expected.Label == "" {
		t.Error("不改原来那一份")
	}
}

// 列表的「为什么」：有权限的看得到原因，没有权限的只有查到哪一步，并写明是藏起来了
func TestIncidentList_Causes(t *testing.T) {
	inc := closedWorkloadIncident()
	inc.Impacted, inc.Source, inc.PeakRiskLevel, inc.RiskBasis = []aiops.IncidentLinkRef{}, "detected", "high", "engine"
	q := &stubIncidentQuery{incidents: []*aiops.Incident{&inc}, causes: map[string]*model.IncidentCause{inc.ID: {State: model.InvestigationStateUnclear, Statement: "可能是数据库", Gap: "数据库的指标"}}}
	cause := func(body map[string]any) map[string]any {
		return body["data"].([]any)[0].(map[string]any)["cause"].(map[string]any)
	}
	operator := listAs(t, q, middleware.RoleOperator, "&cause=unclear&repeated=true")
	if x := cause(operator); operator["causesHidden"] != false || x["statement"] != "可能是数据库" || x["gap"] != "数据库的指标" {
		t.Errorf("2 级：%+v", x)
	}
	guest := listAs(t, q, 0, "")
	if x := cause(guest); guest["causesHidden"] != true || x["state"] != "unclear" || x["statement"] != "" || x["gap"] != "" {
		t.Errorf("访客只看得到查到哪一步：%+v", x)
	}
}

func listAs(t *testing.T, q *stubIncidentQuery, level int, query string) map[string]any {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/v2/aiops/incidents?cluster_id=c1"+query, nil)
	rec := httptest.NewRecorder()
	NewAIOpsIncidentHandler(q).List(rec, req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: 1, Level: level})))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	contract.AssertValid(t, http.MethodGet, "/api/v2/aiops/incidents", http.StatusOK, rec.Body.Bytes())
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body
}

// 事件页要还没好的排在前面；不给时照旧按时刻（AI、别的调用方不变）
func TestIncidentList_ActiveFirstIsPassedOn(t *testing.T) {
	q := &expectedQuery{}
	h := NewAIOpsIncidentHandler(q)
	for _, query := range []string{"&active_first=true", ""} {
		h.List(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v2/aiops/incidents?cluster_id=c1"+query, nil))
	}
	if len(q.asked) != 2 || !q.asked[0].ActiveFirst || q.asked[1].ActiveFirst {
		t.Errorf("%+v", q.asked)
	}
}
