package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/store/database"
)

type capturingAudit struct{ records chan *database.AuditLog }

func (c *capturingAudit) Create(_ context.Context, log *database.AuditLog) error {
	c.records <- log
	return nil
}

// auditedTarget 经审计中间件调一次处理函数，返回审计记录里的对象
func auditedTarget(t *testing.T, resource, pattern, method, path, body string, h http.HandlerFunc) *database.AuditTarget {
	t.Helper()
	repo := &capturingAudit{records: make(chan *database.AuditLog, 1)}
	mux := http.NewServeMux()
	mux.HandleFunc(pattern, middleware.NewAuditRecorder(repo, "").Record(middleware.AuditConfig{Action: "create", Resource: resource})(h))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
	if rec.Code >= 300 {
		t.Fatalf("%s %s：%d %s", method, path, rec.Code, rec.Body)
	}
	select {
	case log := <-repo.records:
		return log.Target
	case <-time.After(2 * time.Second):
		t.Fatal("没有写入审计记录")
		return nil
	}
}

// 新建告警条件：对象是新条件的编号（与修改、删除的对象一栏同一种写法）
func TestConditions_CreateRecordsAuditTarget(t *testing.T) {
	h := NewConditionsHandler(&fakeConditions{})
	got := auditedTarget(t, "alert_condition", "POST /api/v2/notify/conditions", http.MethodPost, "/api/v2/notify/conditions", conditionBody, h.Create)
	if got == nil || got.Kind != "alert_condition" || got.Name != "cond-1" {
		t.Errorf("对象：%+v", got)
	}
}

// 手动建方案：对象是方案要改的那个对象（与容量页建方案同一种写法：命名空间 + 类型/名字）
func TestPlans_CreateRecordsAuditTarget(t *testing.T) {
	h := NewPlansHandler(&fakePlanner{})
	body := `{"clusterId":"c1","change":{"kind":"scale","target":{"kind":"Deployment","namespace":"shop-dev","name":"plan-sandbox"},"replicas":2}}`
	got := auditedTarget(t, "action_plan", "POST /api/v2/plans", http.MethodPost, "/api/v2/plans", body, h.Create)
	if got == nil || got.Namespace != "shop-dev" || got.Name != "deployment/plan-sandbox" {
		t.Errorf("对象：%+v", got)
	}
}

// 抓一次剖析：对象是抓的那个 Pod
func TestProfiles_CaptureRecordsAuditTarget(t *testing.T) {
	h := NewProfilesHandler(&fakeProfiles{})
	body := `{"clusterId":"c1","namespace":"shop","service":"checkout","pod":"checkout-1","kind":"cpu","seconds":10}`
	got := auditedTarget(t, "profile", "POST /api/v2/profiles", http.MethodPost, "/api/v2/profiles", body, h.Capture)
	if got == nil || got.Namespace != "shop" || got.Name != "checkout-1" {
		t.Errorf("对象：%+v", got)
	}
}
