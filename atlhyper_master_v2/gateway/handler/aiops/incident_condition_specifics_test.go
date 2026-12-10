package aiops

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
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

// 裁剪用的权限名与网关权限表一致（2 级的通知设置）
func TestConditionSpecificsPermission_MatchesGateway(t *testing.T) {
	if aiops.ConditionSpecificsPermission != string(middleware.PermNotifyManage) || middleware.MinLevelFor(middleware.PermNotifyManage) != middleware.RoleOperator {
		t.Errorf("ConditionSpecificsPermission = %q", aiops.ConditionSpecificsPermission)
	}
}
