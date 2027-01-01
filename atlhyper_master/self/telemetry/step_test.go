package telemetry

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// 一步一段；出错只标出错，不带原文；取消不算出错
func TestStep(t *testing.T) {
	rec := tracetest.NewSpanRecorder()
	stepTracer = sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)).Tracer("test")
	t.Cleanup(func() { stepTracer = otel.Tracer("AtlHyper/gateway") })
	_, done := Step(context.Background(), "assemble services.map")
	done(nil)
	_, done = Step(context.Background(), "assemble services.list")
	done(errors.New("no such table: people"))
	_, done = Step(context.Background(), "assemble services.detail")
	done(fmt.Errorf("读服务: %w", context.Canceled))
	got := rec.Ended()
	if len(got) != 3 || got[0].Name() != "assemble services.map" || got[0].Status().Code != codes.Unset {
		t.Fatalf("%v", got)
	}
	if st := got[1].Status(); st.Code != codes.Error || st.Description != "" {
		t.Errorf("出错的一步：%+v", st)
	}
	if st := got[2].Status(); st.Code != codes.Unset {
		t.Errorf("看的人走了不算出错：%+v", st)
	}
}
