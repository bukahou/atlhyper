package telemetry

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
	"go.opentelemetry.io/otel/trace"
)

// withRecorder 全局 TracerProvider 换成记在内存里的（HTTPServer 用全局的）
func withRecorder(t *testing.T) *tracetest.SpanRecorder {
	t.Helper()
	rec := tracetest.NewSpanRecorder()
	prev := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)))
	t.Cleanup(func() { otel.SetTracerProvider(prev) })
	return rec
}

// copyRequest 模拟网关里的中间件：往下传的是请求的副本（路由匹配写在副本上，最外层的 otelhttp 看不到）
func copyRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { next.ServeHTTP(w, r.WithContext(r.Context())) })
}

func routeOf(t *testing.T, s sdktrace.ReadOnlySpan) string {
	t.Helper()
	for _, kv := range s.Attributes() {
		if kv.Key == semconv.HTTPRouteKey {
			return kv.Value.AsString()
		}
	}
	return ""
}

// 段名与 http.route 是路由模板，⛔ 不是实际路径；中间件传副本（网关）与直接是路由（Agent 通道）两种都一样
func TestHTTPServer_RouteIsTemplate(t *testing.T) {
	const tmpl = "/api/v2/observe/services/{namespace}/{name}"
	for _, c := range []struct {
		name    string
		wrapMux func(http.Handler) http.Handler
	}{{"中间件传副本", copyRequest}, {"直接是路由", func(h http.Handler) http.Handler { return h }}} {
		t.Run(c.name, func(t *testing.T) {
			rec := withRecorder(t)
			mux := http.NewServeMux()
			mux.HandleFunc("GET "+tmpl, Route(tmpl, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
			h := HTTPServer(c.wrapMux(mux), "/health")
			h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v2/observe/services/shop/gateway?cluster_id=cluster-a", nil))
			spans := rec.Ended()
			if len(spans) != 1 {
				t.Fatalf("一个请求一段，实际 %d 段", len(spans))
			}
			if spans[0].Name() != "GET "+tmpl || routeOf(t, spans[0]) != tmpl {
				t.Errorf("段名 %q、http.route %q：要路由模板", spans[0].Name(), routeOf(t, spans[0]))
			}
		})
	}
}

// 对照：只有 otelhttp、不经 Route 时，中间件传副本的网关上段里没有 http.route（所以每个路由要经 Route）
func TestHTTPServer_WithoutRouteNoHTTPRoute(t *testing.T) {
	rec := withRecorder(t)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v2/items/{id}", func(w http.ResponseWriter, _ *http.Request) {})
	HTTPServer(copyRequest(mux)).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v2/items/abc", nil))
	if spans := rec.Ended(); len(spans) != 1 || routeOf(t, spans[0]) != "" || spans[0].Name() != "GET" {
		t.Fatalf("没经 Route：%v", spans)
	}
}

// skip 里的路径不记段；没匹配到路由的请求只按方法起名
func TestHTTPServer_SkipAndUnmatched(t *testing.T) {
	rec := withRecorder(t)
	mux := http.NewServeMux()
	mux.HandleFunc("/agent/heartbeat", Route("/agent/heartbeat", func(http.ResponseWriter, *http.Request) {}))
	mux.HandleFunc("/agent/snapshot", Route("/agent/snapshot", func(http.ResponseWriter, *http.Request) {}))
	h := HTTPServer(mux, "/agent/heartbeat", "/health")
	for _, p := range []string{"/agent/heartbeat", "/health", "/agent/snapshot", "/no-such-path"} {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, p, nil))
	}
	spans := rec.Ended()
	if len(spans) != 2 || spans[0].Name() != "POST /agent/snapshot" || spans[1].Name() != "POST" || routeOf(t, spans[1]) != "" {
		names := []string{}
		for _, s := range spans {
			names = append(names, s.Name())
		}
		t.Fatalf("心跳与健康检查不记；快照按模板；没匹配到的只按方法：%v", names)
	}
}

// 收请求段不记客户端地址（对端、X-Forwarded-For）与 UA；对照：路由模板、方法、实际路径、状态码照记，段类型仍是 server。
// 入口在装导出之前建好也一样（每次起段时取全局的 TracerProvider）
func TestHTTPServer_NoClientIdentity(t *testing.T) {
	const tmpl = "/api/v2/observe/services/{namespace}/{name}"
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+tmpl, Route(tmpl, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	h := HTTPServer(copyRequest(mux))
	rec := withRecorder(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v2/observe/services/shop/gateway", nil)
	req.RemoteAddr = "203.0.113.7:51234"
	req.Header.Set("X-Forwarded-For", "203.0.113.8")
	req.Header.Set("User-Agent", "client-placeholder/1.0")
	h.ServeHTTP(httptest.NewRecorder(), req)

	spans := rec.Ended()
	if len(spans) != 1 {
		t.Fatalf("一个请求一段，实际 %d 段", len(spans))
	}
	attrs := map[attribute.Key]string{}
	for _, kv := range spans[0].Attributes() {
		attrs[kv.Key] = kv.Value.Emit()
	}
	for _, k := range []attribute.Key{semconv.ClientAddressKey, semconv.NetworkPeerAddressKey, semconv.NetworkPeerPortKey, semconv.UserAgentOriginalKey} {
		if v, ok := attrs[k]; ok {
			t.Errorf("%s=%q 不该记", k, v)
		}
	}
	if attrs[semconv.HTTPRouteKey] != tmpl || attrs[semconv.HTTPRequestMethodKey] != http.MethodGet ||
		attrs[semconv.URLPathKey] != "/api/v2/observe/services/shop/gateway" || attrs[semconv.HTTPResponseStatusCodeKey] != "200" {
		t.Errorf("形状属性照记：%v", attrs)
	}
	if spans[0].SpanKind() != trace.SpanKindServer {
		t.Errorf("段类型 %v，want server", spans[0].SpanKind())
	}
}
