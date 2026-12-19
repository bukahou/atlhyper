package observe

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// 服务时序按请求的命名空间与环境查：省略 env = 全部环境、env= 空串 = 只要没报环境的、env=dev = 只要 dev；
// 不同范围各查一次，回到同一范围用缓存；响应的命名空间是请求的那个，不取快照里同名服务别的命名空间
func TestAPMServiceSeries_NamespaceAndEnvScope(t *testing.T) {
	ops := &paramsOps{}
	h := NewObserveHandler(ops, otelQueryStub{otel: &cluster.OTelSnapshot{APMServices: []apm.APMService{{Name: "gateway", Namespace: "shop-old"}}}})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v2/observe/traces/services/{name}/series", h.APMServiceSeries)
	for i, c := range []struct {
		query  string
		env    *string
		calls  int
		cached bool
	}{
		{"", nil, 1, false},
		{"&env=dev", ptrStr("dev"), 2, false},
		{"&env=prod", ptrStr("prod"), 3, false},
		{"&env=", ptrStr(""), 4, false},
		{"&env=dev", ptrStr("dev"), 4, true}, // 回到 dev：用缓存
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v2/observe/traces/services/gateway/series?cluster_id=c1&namespace=shop&minutes=30"+c.query, nil))
		var body struct {
			Data struct{ Namespace string } `json:"data"`
		}
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &body) != nil || body.Data.Namespace != "shop" {
			t.Fatalf("#%d %q：响应的命名空间是请求的那个：%d %s", i, c.query, rec.Code, rec.Body)
		}
		if len(ops.sent) != c.calls {
			t.Fatalf("#%d %q：发给 Agent %d 次，want %d", i, c.query, len(ops.sent), c.calls)
		}
		if c.cached {
			continue
		}
		sent := ops.sent[len(ops.sent)-1]
		env, has := sent["env"]
		if sent["namespace"] != "shop" || has != (c.env != nil) || (c.env != nil && env != *c.env) {
			t.Errorf("#%d %q：发出的范围 %v", i, c.query, sent)
		}
	}
}

func ptrStr(s string) *string { return &s }
