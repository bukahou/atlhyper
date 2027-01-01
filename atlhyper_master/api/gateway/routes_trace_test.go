package gateway

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"

	"AtlHyper/atlhyper_master/self/telemetry"
)

// 网关收请求一侧的段：每个路由的段名与 http.route 是注册时的模板（经过认证等中间件也一样）；
// 健康检查与 AI 对话（流式）不记
func TestGateway_ServerSpansUseRouteTemplate(t *testing.T) {
	rec := tracetest.NewSpanRecorder()
	prev := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)))
	t.Cleanup(func() { otel.SetTracerProvider(prev) })

	h := telemetry.HTTPServer(testRouter(t), untracedPaths...)
	for _, c := range []struct{ method, path string }{
		{http.MethodGet, "/health"},
		{http.MethodPost, "/api/v2/ai/chat"},
		// 访客在权限检查处被拒（401），段照样按路由起名
		{http.MethodPost, "/api/v2/observe/services/shop/gateway/conformance/recheck?cluster_id=cluster-a"},
	} {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(c.method, c.path, nil))
	}
	spans := rec.Ended()
	if len(spans) != 1 {
		t.Fatalf("只记重查那一个请求，实际 %d 段", len(spans))
	}
	const tmpl = "/api/v2/observe/services/{namespace}/{name}/conformance/recheck"
	var route string
	for _, kv := range spans[0].Attributes() {
		if kv.Key == semconv.HTTPRouteKey {
			route = kv.Value.AsString()
		}
	}
	if spans[0].Name() != "POST "+tmpl || route != tmpl {
		t.Errorf("段名 %q、http.route %q：要模板", spans[0].Name(), route)
	}
}
