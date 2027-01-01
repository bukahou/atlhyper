package aiops

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

func pageGet(h http.HandlerFunc, level int) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.SetPathValue("id", "inc-1")
	if level > 0 {
		req = req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: 1, Level: level}))
	}
	rec := httptest.NewRecorder()
	h(rec, req)
	return rec
}

// 故障链里的时间线：事件的变化与有关的变更按时间排在一起；访客看不到操作人、条件名、条件设的线，看得到的条数一样多
func TestIncidentChain_TimelineByViewer(t *testing.T) {
	at := func(m int) time.Time { return time.Date(2026, 12, 20, 2, m, 0, 0, time.UTC) }
	detail := &aiops.IncidentDetail{Incident: aiops.Incident{ID: "inc-1", StartedAt: at(10)}, TimelineView: []aiops.IncidentTimelineItem{
		{At: at(10), Kind: aiops.TimelineItemCreated},
		{At: at(14), Kind: aiops.TimelineItemConditionMatched, Condition: "结账错误率", Severity: "high"},
		{At: at(16), Kind: aiops.TimelineItemClaimed, Actor: "alice"},
	}}
	out := func() *model.IncidentChain {
		return &model.IncidentChain{Changes: []model.ChangeItem{{ID: "later", At: "2026-12-20T02:12:00Z"}, {ID: "deploy", At: "2026-12-20T02:08:00Z"}},
			Brief: model.ChainBrief{Line: &model.ChainLine{Value: 5, Unit: "percent", Basis: model.ChainLineCondition}}}
	}
	for _, c := range []struct {
		name      string
		level     int
		see       bool
		condition string
	}{{"访客", 0, false, ""}, {"操作员", middleware.RoleOperator, true, "结账错误率"}} {
		rec := pageGet(NewAIOpsIncidentHandler(&chainStub{out: out(), detail: detail}).Chain, c.level)
		var got model.IncidentChain
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("%s：%d %v", c.name, rec.Code, err)
		}
		order := []string{}
		for _, e := range got.Timeline {
			switch {
			case e.Change != nil:
				order = append(order, e.Change.ID)
			case e.Event != nil:
				order = append(order, e.Event.Kind)
			}
		}
		if s := strings.Join(order, " "); s != "deploy created later condition_matched claimed" {
			t.Fatalf("%s：按时间排在一起：%s", c.name, s)
		}
		if ev := got.Timeline[3].Event; ev.Condition != c.condition || ev.ConditionHidden == c.see {
			t.Errorf("%s：条件名 %q、隐藏 %v", c.name, ev.Condition, ev.ConditionHidden)
		}
		if ev := got.Timeline[4].Event; (ev.Actor != "") != c.see {
			t.Errorf("%s：操作人 %q", c.name, ev.Actor)
		}
		if (got.Brief.Line != nil) != c.see {
			t.Errorf("%s：条件设的线只给能看条件阈值的人：%+v", c.name, got.Brief.Line)
		}
	}
	builtin := out()
	builtin.Brief.Line.Basis = model.ChainLineBuiltin
	var got model.IncidentChain
	if err := json.Unmarshal(pageGet(NewAIOpsIncidentHandler(&chainStub{out: builtin, detail: detail}).Chain, 0).Body.Bytes(), &got); err != nil || got.Brief.Line == nil {
		t.Errorf("系统自己的固定门槛谁都能看：%+v %v", got.Brief.Line, err)
	}
}

// 没有调查权限的访客：详情里看得到原因查到哪一步，看不到别的
func TestIncidentDetail_VisitorSeesInvestigationState(t *testing.T) {
	detail := &aiops.IncidentDetail{Incident: aiops.Incident{ID: "inc-1"}, InvestigationState: model.InvestigationStateFound}
	rec := pageGet(NewAIOpsIncidentHandler(&stubIncidentQuery{detail: detail}).Detail, 0)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"investigationState":"found"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if rec := pageGet(NewAIOpsIncidentHandler(&stubIncidentQuery{}).Detail, 0); rec.Code != http.StatusNotFound {
		t.Errorf("事件号不存在：%d", rec.Code)
	}
}
