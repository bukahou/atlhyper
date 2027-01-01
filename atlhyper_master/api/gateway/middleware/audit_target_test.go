package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// auditViaMux 经真的路由表走一遍（路径参数只有路由过后才有），返回写下的审计记录
func auditViaMux(t *testing.T, pattern, resource, target string, handle http.HandlerFunc) *database.AuditLog {
	t.Helper()
	repo := &recordingAuditRepo{records: make(chan *database.AuditLog, 1)}
	mux := http.NewServeMux()
	mux.HandleFunc(pattern, NewAuditRecorder(repo, "").Record(AuditConfig{Action: "update", Resource: resource})(handle))
	mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, target, nil))
	select {
	case record := <-repo.records:
		return record
	case <-time.After(2 * time.Second):
		t.Fatal("没有写入审计记录")
		return nil
	}
}

func ok(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }

// 对象：路径参数里的 namespace / name 各归各位，其余按顺序连起来；处理函数交过来的优先；都没有为 nil
func TestAudit_Target(t *testing.T) {
	cases := []struct {
		name, pattern, resource, target string
		handle                          http.HandlerFunc
		want                            *database.AuditTarget
	}{
		{"单个参数", "POST /api/v2/notify/receivers/{id}", "notify_receiver", "/api/v2/notify/receivers/7", ok,
			&database.AuditTarget{Kind: "notify_receiver", Name: "7"}},
		{"两段", "POST /api/github/repos/{owner}/{repo}/services", "github_repo_services", "/api/github/repos/acme/shop/services", ok,
			&database.AuditTarget{Kind: "github_repo_services", Name: "acme/shop"}},
		{"命名空间与名字", "POST /api/v2/capacity/rightsizing/{namespace}/{kind}/{name}/plan", "action_plan", "/api/v2/capacity/rightsizing/shop/deployment/api/plan", ok,
			&database.AuditTarget{Kind: "action_plan", Namespace: "shop", Name: "deployment/api"}},
		{"处理函数交的优先", "POST /api/v2/ops/secrets/data", "secret", "/api/v2/ops/secrets/data", func(w http.ResponseWriter, r *http.Request) {
			RecordAuditTarget(r.Context(), "data", "db-auth")
			w.WriteHeader(http.StatusOK)
		}, &database.AuditTarget{Kind: "secret", Namespace: "data", Name: "db-auth"}},
		{"没有对象", "POST /api/v2/notify/policy", "notify_policy", "/api/v2/notify/policy", ok, nil},
	}
	for _, c := range cases {
		got := auditViaMux(t, c.pattern, c.resource, c.target, c.handle)
		if (got.Target == nil) != (c.want == nil) || (got.Target != nil && *got.Target != *c.want) {
			t.Errorf("%s：%+v，want %+v", c.name, got.Target, c.want)
		}
	}
}
