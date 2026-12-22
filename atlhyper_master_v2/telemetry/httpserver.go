package telemetry

import (
	"net/http"
	"slices"
	"strings"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/metric/noop"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
	"go.opentelemetry.io/otel/trace"
)

// HTTPServer 给一个 HTTP 入口加收请求一侧的段（otelhttp，经 requestTracerProvider 用全局的 TracerProvider；没导出时是空实现）。
// 段名起初是请求方法，匹配到路由后由 Route 改成「方法 路由模板」并写上 http.route；
// skip 里的路径（逐字比 URL.Path）不记：健康检查、不带信息量的高频通道、长时间不结束的流。
// 不记 HTTP 指标（只要段：指标会让共用的 ClickHouse 多写一组时序）；不记客户端地址与 UA（见 omittedRequestAttrs）
func HTTPServer(h http.Handler, skip ...string) http.Handler {
	return otelhttp.NewHandler(h, "",
		otelhttp.WithTracerProvider(requestTracerProvider{}),
		otelhttp.WithMeterProvider(noop.NewMeterProvider()),
		otelhttp.WithFilter(func(r *http.Request) bool { return !slices.Contains(skip, r.URL.Path) }),
		otelhttp.WithSpanNameFormatter(spanName),
	)
}

// spanName 段名：请求方法，匹配到了路由时加上路由模板（otelhttp 在请求结束、请求上带着匹配到的模式时会再取一次，
// 与 Route 写的保持一致）
func spanName(_ string, r *http.Request) string {
	if i := strings.IndexByte(r.Pattern, '/'); i >= 0 {
		return r.Method + " " + r.Pattern[i:]
	}
	return r.Method
}

// Route 匹配到路由后：段名改成「方法 路由模板」、写上 http.route（模板，如 /api/v2/observe/services/{namespace}/{name}；
// ⛔ 不写实际路径：实际路径里带着各对象的名字，按它分组会一个对象一组）
func Route(route string, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if span := trace.SpanFromContext(r.Context()); span.IsRecording() {
			span.SetName(r.Method + " " + route)
			span.SetAttributes(semconv.HTTPRoute(route))
		}
		h(w, r)
	}
}
