package overview

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"AtlHyper/atlhyper_master/api/insight"
)

// 主控刚起来、集群还没上报时打开页面：「拼结论」这一步是还没有数据，不记成主控自己的出错；真的没拼成照旧标出错
func TestInsight_StepNotReadyIsNotAFailure(t *testing.T) {
	rec := tracetest.NewSpanRecorder()
	before := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)))
	t.Cleanup(func() { otel.SetTracerProvider(before) })
	for _, err := range []error{insight.ErrNotReady, errors.New("no such table: nodes")} {
		NewInsightHandler(&fakeBuilder{err: err}, nil).ForScope("infra")(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v2/insights/infra?cluster_id=c1", nil))
	}
	got := rec.Ended()
	if len(got) != 2 || got[0].Name() != "assemble insights.infra" {
		t.Fatalf("%v", got)
	}
	if got[0].Status().Code != codes.Unset || got[1].Status().Code != codes.Error {
		t.Errorf("还没有数据：%+v；没拼成：%+v", got[0].Status(), got[1].Status())
	}
}
