package admin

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

// auditedTarget 经审计中间件（与线上同一个路由模式）调一次处理函数，返回审计记录里的对象
func auditedTarget(t *testing.T, resource, pattern, method, path, body string, h http.HandlerFunc) *database.AuditTarget {
	t.Helper()
	repo := &capturingAudit{records: make(chan *database.AuditLog, 1)}
	mux := http.NewServeMux()
	mux.HandleFunc(pattern, middleware.NewAuditRecorder(repo, "").Record(middleware.AuditConfig{Action: "create", Resource: resource})(h))
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req = req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: 1, Name: "ops-admin", Level: middleware.RoleAdmin}))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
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

// 设置页新建的对象：审计的对象一栏是新对象的编号（与修改、删除时路径上的 {id} 同一种写法）
func TestSettingsCreate_RecordsAuditTarget(t *testing.T) {
	notify := newStubNotifyService()
	nh := NewNotifyHandler(notify, notify)
	sa := NewServiceAccountHandler(&stubServiceAccountSvc{}, &stubServiceAccountSvc{})
	clusters := newClusterRegistryHandlerForTest(&stubClusterRegistrySvc{})
	models := newAIModels(t)
	keyID := models.storedKey("openai", "sk-abcd1234efgh5678", "")
	cases := []struct {
		name, resource, pattern, path, body string
		h                                   http.HandlerFunc
		want                                string
	}{
		{"接收人", "notify_receiver", "POST /api/v2/notify/receivers", "/api/v2/notify/receivers",
			`{"name":"值班频道","type":"slack","enabled":true,"slack":{"webhookUrl":"` + handlerTestWebhook + `"}}`, nh.CreateReceiver, "1"},
		{"规则", "notify_rule", "POST /api/v2/notify/rules", "/api/v2/notify/rules",
			`{"name":"生产高严重度","minSeverity":"high","receiverIds":[]}`, nh.CreateRule, "1"},
		{"静默", "notify_silence", "POST /api/v2/notify/silences", "/api/v2/notify/silences",
			`{"clusterId":"prod","endsAt":"2026-11-15T12:00:00Z","comment":"数据库升级"}`, nh.CreateSilence, "1"},
		{"服务账号", "service_account", "POST /api/v2/admin/service-accounts", "/api/v2/admin/service-accounts",
			`{"name":"chatbot","displayName":"Chatbot","role":0}`, sa.Create, "41"},
		{"模型服务", "ai_provider", "POST /api/v2/ai/providers", "/api/v2/ai/providers",
			`{"name":"p","keyId":` + itoa(keyID) + `,"model":"gpt-4o"}`, models.h.ProvidersHandler, "1"},
		{"模型密钥", "ai_key", "POST /api/v2/ai/keys", "/api/v2/ai/keys",
			`{"provider":"openai","apiKey":"sk-abcd1234efgh5678"}`, models.h.AIKeysHandler, "2"},
		{"集群", "cluster", "POST /api/v2/admin/clusters", "/api/v2/admin/clusters",
			`{"clusterId":"c1","name":"生产","description":""}`, clusters.Register, "c1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := auditedTarget(t, c.resource, c.pattern, http.MethodPost, c.path, c.body, c.h)
			if got == nil || got.Kind != c.resource || got.Name != c.want || got.Namespace != "" {
				t.Errorf("对象：%+v，要 %s/%s", got, c.resource, c.want)
			}
		})
	}
}
