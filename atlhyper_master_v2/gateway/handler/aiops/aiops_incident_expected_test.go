package aiops

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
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
	if windowID, given := x["windowId"]; len(x) != 6 || x["kind"] != "rollout" || x["label"] != "web" || x["labelHidden"] != false || x["until"] != "2026-01-05T03:10:00Z" || x["overdueAt"] != nil || !given || windowID != nil {
		t.Errorf("访客看得到这六项、没有别的；发布的工作负载名照给：%+v", x)
	}
}

// 列表带上最近一次计划内的中断（页面上方那条写它带出几起）；时段的名字与编号只给能管通知设置的人；没有时为 null
func TestIncidentList_LatestExpectedRound(t *testing.T) {
	windowID, longest := int64(7), int64(180)
	round := &aiops.ExpectedRound{Expected: aiops.IncidentExpected{Kind: aiops.ExpectedKindWindow, Label: "每周重启路由器", WindowID: &windowID},
		Total: 22, Recovered: 21, Overdue: 1, ShortestSeconds: &longest, LongestSeconds: &longest}
	q := &roundQuery{stubIncidentQuery: stubIncidentQuery{round: round}}
	list := func(level int, query string) map[string]any {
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
		latest, _ := body["latestExpected"].(map[string]any)
		return latest
	}
	operator := list(middleware.RoleOperator, "&grouped=true&expected=exclude")
	if x, _ := operator["expected"].(map[string]any); operator["total"] != 22.0 || operator["overdue"] != 1.0 || x["label"] != "每周重启路由器" || x["windowId"] != 7.0 {
		t.Errorf("2 级：%+v", operator)
	}
	if !q.grouped || q.cluster != "c1" {
		t.Errorf("与列表同一个集群、同一种归并视图：%+v", q)
	}
	viewer := list(middleware.RoleViewer, "")
	if x, _ := viewer["expected"].(map[string]any); viewer["total"] != 22.0 || x["label"] != "" || x["labelHidden"] != true || x["windowId"] != nil {
		t.Errorf("1 级拿不到时段的名字与编号：%+v", viewer)
	}
	if q.round = nil; list(middleware.RoleOperator, "") != nil {
		t.Error("没有计划内的中断时为 null")
	}
}

// roundQuery 记下按哪个集群、要不要归并视图问的
type roundQuery struct {
	stubIncidentQuery
	cluster string
	grouped bool
}

func (q *roundQuery) GetAIOpsLatestExpectedRound(_ context.Context, clusterID string, grouped bool) (*aiops.ExpectedRound, error) {
	q.cluster, q.grouped = clusterID, grouped
	return q.round, nil
}
