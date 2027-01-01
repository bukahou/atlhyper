package aiops

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/investigate/investigation"
	"AtlHyper/atlhyper_master/store/database"
)

type capturingAudit struct{ records chan *database.AuditLog }

func (c *capturingAudit) Create(_ context.Context, log *database.AuditLog) error {
	c.records <- log
	return nil
}

// 开始调查：对象是这起事件（编号在请求体里，路径上没有）
func TestAnalyzeHandler_RecordsAuditTarget(t *testing.T) {
	h := newTriggerHandler(&fakeTrigger{running: map[string]bool{}, jobs: map[string]investigation.AnalysisJob{}})
	repo := &capturingAudit{records: make(chan *database.AuditLog, 1)}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v2/aiops/ai/analyze", middleware.NewAuditRecorder(repo, "").Record(middleware.AuditConfig{Action: "execute", Resource: "ai_analysis"})(h.AnalyzeHandler))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v2/aiops/ai/analyze", strings.NewReader(`{"incidentId":"inc-7"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	select {
	case log := <-repo.records:
		if log.Target == nil || log.Target.Kind != "ai_analysis" || log.Target.Name != "inc-7" {
			t.Errorf("对象：%+v", log.Target)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("没有写入审计记录")
	}
}
