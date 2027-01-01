package observe

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/intake/mq"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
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

// 快照里没见过的服务名不下发查询：404 not_found（规格里有）；阳性对照：见过的照常查
func TestAPMServiceSeries_UnknownServiceNotDispatched(t *testing.T) {
	ops := &paramsOps{}
	h := NewObserveHandler(ops, otelQueryStub{otel: &cluster.OTelSnapshot{APMServices: []apm.APMService{{Name: "gateway", Namespace: "shop"}}}})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v2/observe/traces/services/{name}/series", h.APMServiceSeries)
	serve := func(name string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v2/observe/traces/services/"+name+"/series?cluster_id=c1&minutes=30", nil))
		return rec
	}
	rec := serve("no-such-service")
	var body struct{ Code string }
	if rec.Code != http.StatusNotFound || json.Unmarshal(rec.Body.Bytes(), &body) != nil || body.Code != "not_found" || len(ops.sent) != 0 {
		t.Fatalf("没见过的服务名：%d %s，下发 %d 次", rec.Code, rec.Body, len(ops.sent))
	}
	contract.AssertResponse(t, http.MethodGet, "/api/v2/observe/traces/services/{name}/series", http.StatusNotFound, rec.Body.Bytes())
	if rec = serve("gateway"); rec.Code != http.StatusOK || len(ops.sent) != 1 {
		t.Fatalf("见过的服务名照常查：%d %s，下发 %d 次", rec.Code, rec.Body, len(ops.sent))
	}
	// 没有快照时也不下发
	h = NewObserveHandler(ops, otelQueryStub{})
	mux = http.NewServeMux()
	mux.HandleFunc("GET /api/v2/observe/traces/services/{name}/series", h.APMServiceSeries)
	if rec = serve("gateway"); rec.Code != http.StatusNotFound || len(ops.sent) != 1 {
		t.Fatalf("没有快照：%d %s，下发 %d 次", rec.Code, rec.Body, len(ops.sent))
	}
}

type backlogFullOps struct{}

func (backlogFullOps) ExecuteCommandSync(context.Context, *model.CreateCommandRequest, time.Duration) (*command.Result, error) {
	return nil, fmt.Errorf("%w: %w", model.ErrEnqueueFailed, mq.ErrQueryBacklogFull)
}

// 这个集群排着的查询满了：429 rate_limited，带 Retry-After（规格里有）
func TestAPMServiceSeries_QueryBacklogFull(t *testing.T) {
	h := NewObserveHandler(backlogFullOps{}, otelQueryStub{otel: &cluster.OTelSnapshot{APMServices: []apm.APMService{{Name: "gateway", Namespace: "shop"}}}})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v2/observe/traces/services/{name}/series", h.APMServiceSeries)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v2/observe/traces/services/gateway/series?cluster_id=c1&minutes=30", nil))
	var body struct{ Code string }
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" || json.Unmarshal(rec.Body.Bytes(), &body) != nil || body.Code != "rate_limited" {
		t.Fatalf("%d %q %s", rec.Code, rec.Header().Get("Retry-After"), rec.Body)
	}
	contract.AssertResponse(t, http.MethodGet, "/api/v2/observe/traces/services/{name}/series", http.StatusTooManyRequests, rec.Body.Bytes())
}
