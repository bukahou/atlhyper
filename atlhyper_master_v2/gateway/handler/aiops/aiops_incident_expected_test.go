package aiops

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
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

// 访客（不带令牌）看列表：不给 expected 时原样都列；计划内的带哪一种、叫什么、到什么时候；expectedCount 不看 expected 与分页；别的值拒绝
func TestIncidentList_Expected(t *testing.T) {
	until := time.Date(2026, 1, 5, 3, 10, 0, 0, time.UTC)
	q := &expectedQuery{stubIncidentQuery: stubIncidentQuery{incidents: []*aiops.Incident{
		{ID: "normal", State: aiops.StateIncident},
		{ID: "planned", State: aiops.StateIncident, Expected: &aiops.IncidentExpected{Kind: aiops.ExpectedKindRollout, Ref: "shop/deployment/web@7", Label: "web", Until: until}},
	}}}
	h := NewAIOpsIncidentHandler(q)
	get := func(query string) (int, struct {
		Data          []map[string]any `json:"data"`
		Total         int              `json:"total"`
		ExpectedCount int              `json:"expectedCount"`
	}) {
		t.Helper()
		var body struct {
			Data          []map[string]any `json:"data"`
			Total         int              `json:"total"`
			ExpectedCount int              `json:"expectedCount"`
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
		if code != http.StatusOK || len(body.Data) != len(want) || body.Data[0]["id"] != want[0] || body.Total != len(want) || body.ExpectedCount != 1 {
			t.Errorf("%q：%d %+v，要 %v、计划内 1 起", query, code, body, want)
		}
		if first, count := q.asked[0], q.asked[1]; count.Offset != 0 || count.Phase != first.Phase || count.Expected != aiops.ExpectedOnly {
			t.Errorf("%q：数计划内的用同样的筛选、不带分页：%+v", query, count)
		}
	}
	if code, _ := get("&expected=yes"); code != http.StatusBadRequest {
		t.Errorf("别的值要拒绝：%d", code)
	}
	_, body := get("&expected=only")
	x, _ := body.Data[0]["expected"].(map[string]any)
	if len(x) != 5 || x["kind"] != "rollout" || x["label"] != "web" || x["labelHidden"] != false || x["until"] != "2026-01-05T03:10:00Z" || x["overdueAt"] != nil {
		t.Errorf("访客看得到这五项、没有别的；发布的工作负载名照给：%+v", x)
	}
}
