package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

func auditOnce(t *testing.T, h http.HandlerFunc) *database.AuditLog {
	t.Helper()
	repo := &recordingAuditRepo{records: make(chan *database.AuditLog, 1)}
	NewAuditRecorder(repo, "").Record(AuditConfig{Action: "login", Resource: "user"})(h)(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v2/auth/federation/example/callback", nil))
	select {
	case rec := <-repo.records:
		return rec
	case <-time.After(2 * time.Second):
		t.Fatal("没有写入审计记录")
		return nil
	}
}

// 登录请求的主体是访客：登录成功的人由处理函数交给审计；外部身份回调一律 302，成功与否也由处理函数说
func TestAudit_LoginSubjectAndOutcomeFromHandler(t *testing.T) {
	ok := auditOnce(t, func(w http.ResponseWriter, r *http.Request) {
		RecordAuditSubject(r.Context(), 7, "alice", RoleOperator)
		RecordAuditOutcome(r.Context(), true)
		http.Redirect(w, r, "/auth/callback#token=x", http.StatusFound)
	})
	if ok.UserID != 7 || ok.Username != "alice" || ok.Role != RoleOperator || !ok.Success {
		t.Errorf("成功的外部身份登录：%+v", ok)
	}

	failed := auditOnce(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/auth/callback#error=state", http.StatusFound)
	})
	if failed.Success || failed.Username != "" {
		t.Errorf("没交代结果的 302 仍按失败记：%+v", failed)
	}
}
