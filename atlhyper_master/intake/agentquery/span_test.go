package agentquery

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

// 查不成标出错；等的人走了（请求被对方断开、停机）不标
func TestEndQuerySpan_CanceledIsNotAFailure(t *testing.T) {
	rec := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec))
	for _, err := range []error{errors.New("connection refused"), fmt.Errorf("等结果: %w", context.Canceled)} {
		_, span := tp.Tracer("test").Start(t.Context(), "query query_logs.search")
		endQuerySpan(span, true, trace.SpanContext{}, err)
	}
	if got := rec.Ended(); got[0].Status().Code != codes.Error || got[1].Status().Code != codes.Unset || len(got[1].Attributes()) != 1 {
		t.Errorf("%+v / %+v", got[0].Status(), got[1].Status())
	}
}
