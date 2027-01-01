package agentquery

import (
	"context"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"AtlHyper/common/logger"
	"AtlHyper/model/apm"
	"AtlHyper/model/command"
)

var tracer = otel.Tracer("AtlHyper/agentquery")

// startQuerySpan 要等 Agent 的一次查询（用上还没过期的那一份时不记）：段名是「query 动作.子动作」，⛔ 不带查询条件。
// 真去查的那一次，下面有排队、执行两段（指令服务记）
func startQuerySpan(ctx context.Context, action string, params map[string]any) (context.Context, trace.Span) {
	return tracer.Start(ctx, "query "+command.QueryName(action, params), trace.WithSpanKind(trace.SpanKindInternal))
}

// endQuerySpan asked 为假：没有另发指令，等的是同时到达的同一条查询，链到那一次的段。失败时记类别，⛔ 不记原文；等的人走了不算失败
func endQuerySpan(span trace.Span, asked bool, answeredBy trace.SpanContext, err error) {
	span.SetAttributes(attribute.Bool(apm.AtlHyperAttrQueryShared, !asked))
	if !asked && answeredBy.IsValid() {
		span.AddLink(trace.Link{SpanContext: answeredBy})
	}
	if err != nil && !logger.Canceled(err) {
		kind := FailureOf(err)
		span.SetAttributes(attribute.String(apm.AttrErrorType, kind))
		span.SetStatus(codes.Error, kind)
	}
	span.End()
}
