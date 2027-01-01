package aiops

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/shared/aiops"
)

// 事件详情时间线里「调查没有完成」那一条：被退回各处的原因与调查结论同一个权限（2 级），1 级只给位置、栏、类别
func TestIncidentDetail_RejectionTextByLevel(t *testing.T) {
	inc := closedWorkloadIncident()
	raw := `{"role":"analysis","trigger":"manual","auto":false,"errorCode":"ai_report_rejected","startedAt":"2026-12-08T09:00:00Z","reportRejections":1,"rejectedParts":["change"],` +
		`"rejections":[{"round":2,"field":"proposals[0].change.image","section":"change","category":"invalid_value","detail":"写成 shop/web:latest"}]}`
	detail := &aiops.IncidentDetail{Incident: inc, Timeline: []*aiops.IncidentTimeline{{EventType: aiops.TimelineInvestigationFailed, Detail: raw}},
		TimelineView: []aiops.IncidentTimelineItem{{Kind: aiops.TimelineItemInvestigationFailed, Failure: &aiops.InvestigationFailure{Role: aiops.InvestigationRoleAnalysis,
			ErrorCode: "ai_report_rejected", RejectedParts: []string{"change"},
			Rejections: []aiops.InvestigationRejectedPoint{{Round: 2, Field: "proposals[0].change.image", Section: "change", Category: "invalid_value", Detail: "写成 shop/web:latest"}}}}}}
	h := NewAIOpsIncidentHandler(&stubIncidentQuery{detail: detail, incidents: []*aiops.Incident{&inc}})
	serve := func(level int) string {
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v2/aiops/incidents/{id}", h.Detail)
		req := httptest.NewRequest(http.MethodGet, "/api/v2/aiops/incidents/inc-1", nil)
		req = req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: 1, Level: level}))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Body.String()
	}
	for _, level := range []int{middleware.RoleMember, middleware.RoleViewer} {
		body := serve(level)
		if strings.Contains(body, "shop/web") || !strings.Contains(body, "proposals[0].change.image") {
			t.Errorf("%d 级：不给原因、照给位置：%s", level, body)
		}
	}
	if body := serve(middleware.RoleOperator); strings.Count(body, "shop/web") != 2 {
		t.Errorf("2 级：原文与展示都给原因：%s", body)
	}
}
