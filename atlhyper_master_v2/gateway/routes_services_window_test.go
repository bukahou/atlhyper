package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// 服务列表、依赖图、服务详情三个接口与其他观测接口一样认 from / to：格式与先后在进处理器前核对（400 invalid_params）
func TestRoutes_ServicesAcceptFromTo(t *testing.T) {
	h := testRouter(t)
	reversed := "cluster_id=c1&from=2026-12-02T00:00:00Z&to=2026-12-01T00:00:00Z"
	for _, path := range []string{
		"/api/v2/observe/services",
		"/api/v2/observe/services/map",
		"/api/v2/observe/services/ns1/svc1",
	} {
		req := httptest.NewRequest(http.MethodGet, path+"?"+reversed, nil)
		rec := httptest.NewRecorder()
		func() {
			defer func() { _ = recover() }()
			h.ServeHTTP(rec, req)
		}()
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s from 晚于 to：状态 %d，want 400", path, rec.Code)
			continue
		}
		var body struct {
			Code string `json:"code"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if body.Code != "invalid_params" {
			t.Errorf("%s 错误码 %q，want invalid_params", path, body.Code)
		}
	}
}
