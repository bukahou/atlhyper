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

// 自定告警条件的名字与阈值：没有通知设置权限的人（访客、1 级）在事件列表与详情里都拿不到；2 级拿得到
func TestIncidentConditionSpecificsByLevel(t *testing.T) {
	const name, threshold = "示例条件名", "4 次 > 3 次"
	inc := closedWorkloadIncident()
	inc.Source, inc.ConditionID, inc.ConditionName = "condition", "cond-1", name
	detail := &aiops.IncidentDetail{Incident: inc,
		Evidence:     []aiops.IncidentEvidence{{Signal: aiops.SignalAlertCondition, Reason: "error_group.count_15m", Detail: "告警条件「" + name + "」：" + threshold}},
		Timeline:     []*aiops.IncidentTimeline{{EventType: aiops.TimelineAnomalyDetected, Detail: "告警条件「" + name + "」：" + threshold}},
		TimelineView: []aiops.IncidentTimelineItem{{Kind: aiops.TimelineItemConditionMatched, Condition: name}},
	}
	h := NewAIOpsIncidentHandler(&stubIncidentQuery{detail: detail, incidents: []*aiops.Incident{&inc}})
	serve := func(level int, path string, handle http.HandlerFunc, pattern string) string {
		mux := http.NewServeMux()
		mux.HandleFunc(pattern, handle)
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req = req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: 1, Level: level}))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Body.String()
	}
	for _, c := range []struct {
		path, pattern string
		handle        http.HandlerFunc
	}{
		{"/api/v2/aiops/incidents/inc-1", "GET /api/v2/aiops/incidents/{id}", h.Detail},
		{"/api/v2/aiops/incidents?cluster_id=c1", "GET /api/v2/aiops/incidents", h.List},
	} {
		for _, level := range []int{middleware.RoleMember, middleware.RoleViewer} {
			body := serve(level, c.path, c.handle, c.pattern)
			for _, leak := range []string{name, threshold} {
				if strings.Contains(body, leak) {
					t.Errorf("%s 级 %d 不应拿到 %q：%s", c.path, level, leak, body)
				}
			}
			if !strings.Contains(body, `"conditionHidden":true`) || !strings.Contains(body, `"source":"condition"`) {
				t.Errorf("%s 级 %d 仍要知道是条件开的、名字被隐去：%s", c.path, level, body)
			}
		}
		if ops := serve(middleware.RoleOperator, c.path, c.handle, c.pattern); !strings.Contains(ops, name) || strings.Contains(ops, `"conditionHidden":true`) {
			t.Errorf("%s 2 级应拿得到条件名：%s", c.path, ops)
		}
	}
}

// 维护时段的名字：没有通知设置权限的人在列表与详情（页头、时间线的展示与原文）里都拿不到，只知道是维护时段；2 级拿得到
// 列表把合成一行的几起一起给；其中条件开的那一起，同样不给没有权限的人看条件的名字与数
func TestIncidentList_FoldedByLevel(t *testing.T) {
	const name = "示例条件名"
	inc := closedWorkloadIncident()
	inc.Impacted = []aiops.IncidentLinkRef{{IncidentID: "inc-2", SubjectName: "web", StartedAt: inc.StartedAt.Add(time.Minute), What: &aiops.IncidentWhat{Kind: "condition", Condition: &aiops.WhatCondition{Name: name}}}}
	h := NewAIOpsIncidentHandler(&stubIncidentQuery{incidents: []*aiops.Incident{&inc}})
	for _, level := range []int{middleware.RoleMember, middleware.RoleOperator} {
		req := httptest.NewRequest(http.MethodGet, "/api/v2/aiops/incidents?cluster_id=c1", nil)
		rec := httptest.NewRecorder()
		h.List(rec, req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: 1, Level: level})))
		var body struct {
			Data []struct{ Folded []model.IncidentFoldMember }
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || len(body.Data) != 1 || len(body.Data[0].Folded) != 2 {
			t.Fatalf("级 %d：%v %s", level, err, rec.Body)
		}
		if f := body.Data[0].Folded; f[0].IncidentID != inc.ID || !f[0].Source || f[1].IncidentID != "inc-2" || f[1].AfterSeconds != 60 {
			t.Errorf("级 %d：合成一行的几起 %+v", level, f)
		}
		if strings.Contains(rec.Body.String(), name) != (level >= middleware.RoleOperator) {
			t.Errorf("级 %d 看到的条件名不对：%s", level, rec.Body)
		}
	}
}

func TestIncidentWindowNameByLevel(t *testing.T) {
	const name = "示例时段名"
	inc := closedWorkloadIncident()
	overdueAt := inc.StartedAt.Add(time.Minute)
	inc.Expected = &aiops.IncidentExpected{Kind: aiops.ExpectedKindWindow, Label: name, Ref: "7", Until: overdueAt, OverdueAt: &overdueAt}
	overdue := aiops.ExpectedOverdueDetail{Kind: aiops.ExpectedKindWindow, Label: name, Reason: aiops.OverdueWindowEnded}
	raw, _ := json.Marshal(overdue)
	detail := &aiops.IncidentDetail{Incident: inc, Timeline: []*aiops.IncidentTimeline{{EventType: aiops.TimelineExpectedOverdue, Detail: string(raw)}},
		TimelineView: []aiops.IncidentTimelineItem{{Kind: aiops.TimelineItemExpectedOverdue, Expected: &overdue}}}
	h := NewAIOpsIncidentHandler(&stubIncidentQuery{detail: detail, incidents: []*aiops.Incident{&inc}})
	for _, c := range []struct {
		path, pattern string
		handle        http.HandlerFunc
		hidden        int // 标着「隐去了」的有几处（详情：页头、时间线的展示与原文）
	}{
		{"/api/v2/aiops/incidents/inc-1", "GET /api/v2/aiops/incidents/{id}", h.Detail, 3},
		{"/api/v2/aiops/incidents?cluster_id=c1", "GET /api/v2/aiops/incidents", h.List, 1},
	} {
		for _, level := range []int{middleware.RoleMember, middleware.RoleViewer, middleware.RoleOperator} {
			mux := http.NewServeMux()
			mux.HandleFunc(c.pattern, c.handle)
			req := httptest.NewRequest(http.MethodGet, c.path, nil)
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: 1, Level: level})))
			body, allowed := rec.Body.String(), level >= middleware.RoleOperator
			hidden := strings.Count(body, `"labelHidden":true`) + strings.Count(body, `\"labelHidden\":true`)
			if strings.Contains(body, name) != allowed || (allowed && hidden != 0) || (!allowed && hidden != c.hidden) || !strings.Contains(body, `"kind":"window"`) {
				t.Errorf("%s 级 %d：给不给名字 %v、隐去 %d 处：%s", c.path, level, allowed, hidden, body)
			}
		}
	}
	if inc.Expected.Label != name || detail.TimelineView[0].Expected.Label != name {
		t.Error("不改原对象")
	}
}

// 裁剪用的权限名与网关权限表一致（2 级的通知设置）；读调查结论与复盘的人至少是同一级（给模型的材料里带时段名与条件名）
func TestConditionSpecificsPermission_MatchesGateway(t *testing.T) {
	if aiops.ConditionSpecificsPermission != string(middleware.PermNotifyManage) || middleware.MinLevelFor(middleware.PermNotifyManage) != middleware.RoleOperator {
		t.Errorf("ConditionSpecificsPermission = %q", aiops.ConditionSpecificsPermission)
	}
	for _, perm := range []middleware.Permission{model.InvestigationPermission, middleware.PermIncidentManage} {
		if middleware.MinLevelFor(perm) < middleware.MinLevelFor(middleware.PermNotifyManage) {
			t.Errorf("%s 比通知设置低：模型写的内容会把时段名带给看不到它的人", perm)
		}
	}
}
