package telemetry

import (
	"context"
	"errors"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// 一步一段；出错只标出错，不带原文
func TestStep(t *testing.T) {
	rec := tracetest.NewSpanRecorder()
	stepTracer = sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)).Tracer("test")
	t.Cleanup(func() { stepTracer = otel.Tracer("AtlHyper/gateway") })
	_, done := Step(context.Background(), "assemble services.map")
	done(nil)
	_, done = Step(context.Background(), "assemble services.list")
	done(errors.New("no such table: people"))
	got := rec.Ended()
	if len(got) != 2 || got[0].Name() != "assemble services.map" || got[0].Status().Code != codes.Unset {
		t.Fatalf("%v", got)
	}
	if st := got[1].Status(); st.Code != codes.Error || st.Description != "" {
		t.Errorf("出错的一步：%+v", st)
	}
}
