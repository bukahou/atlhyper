package handlertest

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

// CapturingAudit 收下审计记录，不写库
type CapturingAudit struct{ Records chan *database.AuditLog }

func (c *CapturingAudit) Create(_ context.Context, log *database.AuditLog) error {
	c.Records <- log
	return nil
}

// AuditedTarget 经审计中间件调一次处理函数，返回审计记录里的对象
func AuditedTarget(t *testing.T, resource, pattern, method, path, body string, h http.HandlerFunc) *database.AuditTarget {
	t.Helper()
	repo := &CapturingAudit{Records: make(chan *database.AuditLog, 1)}
	mux := http.NewServeMux()
	mux.HandleFunc(pattern, middleware.NewAuditRecorder(repo, "").Record(middleware.AuditConfig{Action: "create", Resource: resource})(h))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
	if rec.Code >= 300 {
		t.Fatalf("%s %s：%d %s", method, path, rec.Code, rec.Body)
	}
	select {
	case log := <-repo.Records:
		return log.Target
	case <-time.After(2 * time.Second):
		t.Fatal("没有写入审计记录")
		return nil
	}
}
