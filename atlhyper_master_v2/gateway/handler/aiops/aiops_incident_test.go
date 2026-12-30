package aiops

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/service"
)

// stubIncidentQuery 只实现事件列表与详情两个查询
type stubIncidentQuery struct {
	service.Query
	incidents []*aiops.Incident
	detail    *aiops.IncidentDetail
	detailErr error
	target    *model.ConditionTargetView
	planned   []aiops.PlannedRepeat
	causes    map[string]*model.IncidentCause
	envGroups map[string]string
}

func (s *stubIncidentQuery) IncidentEnvGroups(context.Context, string, []*aiops.Incident) (map[string]string, error) {
	return s.envGroups, nil
}

func (s *stubIncidentQuery) GetIncidentConditionTarget(context.Context, *aiops.Incident) *model.ConditionTargetView {
	return s.target
}

func (s *stubIncidentQuery) GetAIOpsIncidents(context.Context, aiops.IncidentQueryOpts) ([]*aiops.Incident, int, error) {
	return s.incidents, len(s.incidents), nil
}

func (s *stubIncidentQuery) GetAIOpsIncidentCounts(context.Context, string, bool) (*aiops.IncidentCounts, error) {
	return &aiops.IncidentCounts{}, nil
}

func (s *stubIncidentQuery) GetAIOpsPlannedRepeats(context.Context, string) ([]aiops.PlannedRepeat, error) {
	return append([]aiops.PlannedRepeat{}, s.planned...), nil
}

func (s *stubIncidentQuery) GetIncidentCauses(context.Context, string, []string) (map[string]*model.IncidentCause, error) {
	return s.causes, nil
}

func (s *stubIncidentQuery) GetAIOpsIncidentDetail(context.Context, string) (*aiops.IncidentDetail, error) {
	return s.detail, s.detailErr
}

func closedWorkloadIncident() aiops.Incident {
	startedAt := time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC)
	escalatedAt := startedAt.Add(7 * time.Minute)
	resolvedAt := startedAt.Add(50 * time.Hour)
	return aiops.Incident{
		ID: "inc-1", ClusterID: "c1", State: aiops.StateStable, Severity: "high",
		Subject: "shop/deployment/api", SubjectType: "deployment", RootCause: "shop/pod/api-a",
		PeakRisk: 0.75, StartedAt: startedAt, EscalatedAt: &escalatedAt, ResolvedAt: &resolvedAt,
		CloseReason: aiops.CloseReasonRecovered, Recurrence: 2,
	}
}

func serveJSON(t *testing.T, handle http.HandlerFunc, target string) map[string]any {
	t.Helper()
	recorder := httptest.NewRecorder()
	handle(recorder, httptest.NewRequest(http.MethodGet, target, nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("GET %s = %d: %s", target, recorder.Code, recorder.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("响应不是 JSON: %v", err)
	}
	return body
}

// assertSubjectFields 事件的主体、升级时间、关闭原因以 camelCase 出现在响应里
func assertSubjectFields(t *testing.T, incident map[string]any) {
	t.Helper()
	want := map[string]any{
		"subject":     "shop/deployment/api",
		"subjectType": "deployment",
		"escalatedAt": "2026-01-01T08:07:00Z",
		"closeReason": "recovered",
		"severity":    "high", // 已关闭的事件仍带着峰值严重度
		"rootCause":   "shop/pod/api-a",
		"recurrence":  float64(2),
	}
	for key, value := range want {
		if got, ok := incident[key]; !ok || got != value {
			t.Errorf("%s = %v（存在=%v），want %v", key, got, ok, value)
		}
	}
}

func TestIncidentList_ExposesSubjectFields(t *testing.T) {
	inc := closedWorkloadIncident()
	h := NewAIOpsIncidentHandler(&stubIncidentQuery{incidents: []*aiops.Incident{&inc}})

	body := serveJSON(t, h.List, "/api/v2/aiops/incidents?cluster_id=c1")

	data, ok := body["data"].([]any)
	if !ok || len(data) != 1 {
		t.Fatalf("data 应有 1 条事件，实际 %v", body["data"])
	}
	assertSubjectFields(t, data[0].(map[string]any))
}

func TestIncidentDetail_ExposesSubjectFields(t *testing.T) {
	detail := &aiops.IncidentDetail{
		Incident: closedWorkloadIncident(),
		Entities: []*aiops.IncidentEntity{
			{IncidentID: "inc-1", EntityKey: "shop/pod/api-a", EntityType: "pod", RLocal: 0.8, RFinal: 0.75, Role: "root_cause"},
			{IncidentID: "inc-1", EntityKey: "shop/pod/api-b", EntityType: "pod", RLocal: 0.3, RFinal: 0.3, Role: "affected"},
		},
	}
	h := NewAIOpsIncidentHandler(&stubIncidentQuery{detail: detail})

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v2/aiops/incidents/{id}", h.Detail)
	body := serveJSON(t, mux.ServeHTTP, "/api/v2/aiops/incidents/inc-1")

	assertSubjectFields(t, body)
	// 风险值的刻度约定不变：详情里是 [0, 100]
	if body["peakRisk"] != float64(75) {
		t.Errorf("peakRisk = %v, want 75", body["peakRisk"])
	}
	entities, _ := body["entities"].([]any)
	if len(entities) != 2 || entities[0].(map[string]any)["rFinal"] != float64(75) {
		t.Errorf("成员实体应带出且风险为 [0, 100] 刻度: %v", body["entities"])
	}
}

// 从未升级、尚未关闭的事件：escalatedAt 为 null、closeReason 为空串（字段始终存在）
func TestIncidentList_OpenIncidentHasNullEscalatedAt(t *testing.T) {
	inc := aiops.Incident{ID: "inc-2", ClusterID: "c1", State: aiops.StateWarning, Severity: "low",
		Subject: "shop/service/api", SubjectType: "service", RootCause: "shop/service/api"}
	h := NewAIOpsIncidentHandler(&stubIncidentQuery{incidents: []*aiops.Incident{&inc}})

	body := serveJSON(t, h.List, "/api/v2/aiops/incidents?cluster_id=c1")

	got := body["data"].([]any)[0].(map[string]any)
	if value, ok := got["escalatedAt"]; !ok || value != nil {
		t.Errorf("escalatedAt 应存在且为 null，实际 %v（存在=%v）", value, ok)
	}
	if value, ok := got["closeReason"]; !ok || value != "" {
		t.Errorf("closeReason 应存在且为空串，实际 %v（存在=%v）", value, ok)
	}
}

// 列表与事件模式里的峰值风险和详情用同一个 0-100 刻度
func TestScaleIncidents_PeakRiskToPercent(t *testing.T) {
	src := []*aiops.Incident{{ID: "inc-1", PeakRisk: 0.75}}

	scaled := ScaleIncidents(src)
	if scaled[0].PeakRisk != 75 {
		t.Errorf("列表的 peakRisk = %v，期望 75", scaled[0].PeakRisk)
	}
	if src[0].PeakRisk != 0.75 {
		t.Errorf("换算不应改动原对象，实际 %v", src[0].PeakRisk)
	}

	patterns := ScaleIncidentPatterns([]*aiops.IncidentPattern{{EntityKey: "shop/deployment/api", Incidents: src}})
	if patterns[0].Incidents[0].PeakRisk != 75 {
		t.Errorf("事件模式的 peakRisk = %v，期望 75", patterns[0].Incidents[0].PeakRisk)
	}
}

// 访客看不到谁在处理、谁转交给谁与留言；1 级看得到。没有名字的人写的是邮箱，更不能漏
func TestIncidentDetail_OperatorsByLevel(t *testing.T) {
	inc := closedWorkloadIncident()
	inc.Owner = &aiops.IncidentOwner{UserID: 7, Name: "alice@example.com"}
	detail := &aiops.IncidentDetail{Incident: inc,
		TimelineView: []aiops.IncidentTimelineItem{{Kind: aiops.TimelineItemHandedOff, Actor: "alice@example.com", Target: "bob", Note: "交给你了"}}}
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
		guest := serve(middleware.RoleMember, c.path, c.handle, c.pattern)
		for _, leak := range []string{"alice", "@", "bob", "交给你了"} {
			if strings.Contains(guest, leak) {
				t.Errorf("%s 访客响应里不应出现 %q：%s", c.path, leak, guest)
			}
		}
		if viewer := serve(middleware.RoleViewer, c.path, c.handle, c.pattern); !strings.Contains(viewer, "alice@example.com") {
			t.Errorf("%s 1 级应看得到处理人：%s", c.path, viewer)
		}
	}
}

// 处理人是不是看的人自己（页面据此不再显示「我来处理」）：详情与列表都按请求的人填
func TestIncidentDetail_OwnerMine(t *testing.T) {
	inc := closedWorkloadIncident()
	inc.Owner = &aiops.IncidentOwner{UserID: 7, Name: "alice"}
	detail := &aiops.IncidentDetail{Incident: inc}
	h := NewAIOpsIncidentHandler(&stubIncidentQuery{detail: detail, incidents: []*aiops.Incident{&inc}})
	serve := func(user int64, path string, handle http.HandlerFunc, pattern string) string {
		mux := http.NewServeMux()
		mux.HandleFunc(pattern, handle)
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req = req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: user, Name: "u", Level: middleware.RoleOperator}))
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
		if body := serve(7, c.path, c.handle, c.pattern); !strings.Contains(body, `"mine":true`) {
			t.Errorf("%s 处理人自己看：%s", c.path, body)
		}
		if body := serve(8, c.path, c.handle, c.pattern); !strings.Contains(body, `"mine":false`) {
			t.Errorf("%s 别人看：%s", c.path, body)
		}
	}
	if inc.Owner.Mine || detail.Owner.Mine {
		t.Error("不应改查询给的原对象")
	}
}

// 0 级可调的接口出错时不把内部错误原文（库路径、SQL 等）返回给看的人
func TestIncidentDetail_InternalErrorNotLeaked(t *testing.T) {
	h := NewAIOpsIncidentHandler(&stubIncidentQuery{detailErr: errors.New("sqlite: no such column: secret_col in /var/lib/atlhyper/db")})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v2/aiops/incidents/{id}", h.Detail)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v2/aiops/incidents/inc-1", nil))
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "sqlite") || strings.Contains(rec.Body.String(), "/var/lib") {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}
