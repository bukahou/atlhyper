package slo

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

type targetOps struct {
	service.Ops
	got *model.UpdateSLOTargetRequest
}

func (o *targetOps) UpsertSLOTarget(_ context.Context, req *model.UpdateSLOTargetRequest) error {
	o.got = req
	return nil
}

type capturingAudit struct{ records chan *database.AuditLog }

func (c *capturingAudit) Create(_ context.Context, log *database.AuditLog) error {
	c.records <- log
	return nil
}

// 修改 SLO 目标：对象是改的那个域名（域名在请求体里，路径上没有）
func TestTargets_UpdateRecordsAuditTarget(t *testing.T) {
	ops := &targetOps{}
	h := NewSLOHandler(nil, ops)
	repo := &capturingAudit{records: make(chan *database.AuditLog, 1)}
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /api/v2/slo/targets", middleware.NewAuditRecorder(repo, "").Record(middleware.AuditConfig{Action: "update", Resource: "slo_target"})(h.UpdateTarget))
	rec := httptest.NewRecorder()
	body := `{"clusterId":"c1","host":"shop.example.com","windowDays":7,"availabilityTarget":99.9,"p95LatencyTarget":300}`
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/v2/slo/targets", strings.NewReader(body)))
	if rec.Code != http.StatusOK || ops.got == nil {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	select {
	case log := <-repo.records:
		if log.Target == nil || log.Target.Kind != "slo_target" || log.Target.Name != "shop.example.com" {
			t.Errorf("对象：%+v", log.Target)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("没有写入审计记录")
	}
}
