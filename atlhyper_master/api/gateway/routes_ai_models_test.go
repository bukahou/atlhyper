package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/api/gateway/middleware"
)

// 模型密钥与模型的写入只有管理员能做：没登录 401，0 到 2 级 403；管理员过得去（请求体、编号写错的回 400）
func TestAIModelWrites_AdminOnly(t *testing.T) {
	for _, r := range []struct{ method, path string }{
		{http.MethodPost, "/api/v2/ai/keys"}, {http.MethodPut, "/api/v2/ai/keys/x"}, {http.MethodDelete, "/api/v2/ai/keys/x"},
		{http.MethodPost, "/api/v2/ai/providers"}, {http.MethodPut, "/api/v2/ai/providers/x"}, {http.MethodDelete, "/api/v2/ai/providers/x"},
	} {
		for level := middleware.RoleMember - 1; level <= middleware.RoleAdmin; level++ {
			h := testRouter(t)
			req := httptest.NewRequest(r.method, r.path, strings.NewReader("not json"))
			want := http.StatusUnauthorized
			if level >= middleware.RoleMember {
				req.Header.Set("Authorization", testBearer(int64(level+1)))
				want = http.StatusForbidden
			}
			if level == middleware.RoleAdmin {
				want = http.StatusBadRequest
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != want {
				t.Errorf("%s %s %d 级：%d，应为 %d", r.method, r.path, level, rec.Code, want)
			}
		}
	}
}
