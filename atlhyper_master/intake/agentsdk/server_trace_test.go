package agentsdk

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// Agent 通道收请求一侧的段：心跳、取指令（长轮询）、健康检查不记；快照、指令结果、探测配置按路由记
func TestRoutes_TracedChannels(t *testing.T) {
	rec := tracetest.NewSpanRecorder()
	prev := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)))
	t.Cleanup(func() { otel.SetTracerProvider(prev) })

	h := (&Server{}).routes()
	for _, p := range []string{"/agent/heartbeat", "/agent/commands", "/health", "/agent/snapshot", "/agent/result", "/agent/probe-targets"} {
		// 不带协议头：处理函数前就被拒，段照样按路由起名
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, p, nil))
	}
	var names []string
	for _, s := range rec.Ended() {
		names = append(names, s.Name())
	}
	want := []string{"POST /agent/snapshot", "POST /agent/result", "POST /agent/probe-targets"}
	if len(names) != len(want) {
		t.Fatalf("记的段：%v，want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Errorf("第 %d 段 %q，want %q", i, names[i], want[i])
		}
	}
}
