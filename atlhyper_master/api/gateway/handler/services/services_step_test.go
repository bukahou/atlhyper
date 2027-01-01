package services

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// 集群还没上报时打开服务列表、依赖图：还没有数据，不记成主控自己的出错
func TestServices_StepNotReadyIsNotAFailure(t *testing.T) {
	rec := tracetest.NewSpanRecorder()
	before := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)))
	t.Cleanup(func() { otel.SetTracerProvider(before) })
	h := NewServicesHandler(unreadServices{}, nil)
	h.List(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v2/observe/services?cluster_id=c1", nil))
	h.Map(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v2/observe/services/map?cluster_id=c1", nil))
	got := rec.Ended()
	if len(got) != 2 {
		t.Fatalf("%v", got)
	}
	for _, s := range got {
		if s.Status().Code != codes.Unset {
			t.Errorf("%s：%+v", s.Name(), s.Status())
		}
	}
}
