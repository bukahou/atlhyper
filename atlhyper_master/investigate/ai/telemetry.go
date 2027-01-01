package ai

import (
	"context"
	"errors"
	"strconv"
	"unicode/utf8"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/model_v3/apm"
)

// AtlHyper 自己调大模型时按 OpenTelemetry 大模型约定记链路：
// 一次调查 / 分析 / 起草 / 摘要是一段 invoke_agent，每一轮问模型是 chat（investigate/llm 的公共层记），每次工具调用是 execute_tool。
// 「AI 应用」页按这些段统计，AtlHyper 自己因此是第一个出现在那里的服务。

var tracer = otel.Tracer(llm.TracerName)

// agentSpan 一次 invoke_agent
type agentSpan struct {
	span trace.Span
}

// startAgentSpan 开始一次 invoke_agent；conversationID 为 0 时不记会话编号，incidentID 为空时不记事件编号
func startAgentSpan(ctx context.Context, agent string, cfg llm.Config, conversationID int64, incidentID string) (context.Context, *agentSpan) {
	kv := []attribute.KeyValue{
		attribute.String(apm.GenAIAttrOperationName, apm.GenAIOpInvokeAgent),
		attribute.String(apm.GenAIAttrAgentName, agent),
		attribute.String(apm.GenAIAttrProviderName, llm.GenAIProviderName(cfg.Provider)),
		attribute.String(apm.GenAIAttrRequestModel, cfg.Model),
	}
	if conversationID > 0 {
		kv = append(kv, attribute.String(apm.GenAIAttrConversationID, strconv.FormatInt(conversationID, 10)))
	}
	if incidentID != "" {
		kv = append(kv, attribute.String(apm.AtlHyperAttrIncidentID, incidentID))
	}
	ctx, span := tracer.Start(ctx, apm.GenAIOpInvokeAgent+" "+agent, trace.WithSpanKind(trace.SpanKindInternal), trace.WithAttributes(kv...))
	return ctx, &agentSpan{span: span}
}

// end err 为 nil 表示这次调用正常结束
func (a *agentSpan) end(err error) {
	if err != nil {
		kind := string(llm.Classify(err))
		a.span.SetAttributes(attribute.String(apm.AttrErrorType, kind))
		a.span.SetStatus(codes.Error, kind)
	}
	a.span.End()
}

// startToolSpan 一次工具调用
func startToolSpan(ctx context.Context, tc *llm.ToolCall) (context.Context, trace.Span) {
	return tracer.Start(ctx, apm.GenAIOpExecuteTool+" "+tc.Name, trace.WithSpanKind(trace.SpanKindInternal), trace.WithAttributes(
		attribute.String(apm.GenAIAttrOperationName, apm.GenAIOpExecuteTool),
		attribute.String(apm.GenAIAttrToolName, tc.Name),
		attribute.String(apm.GenAIAttrToolCallID, tc.ID),
		attribute.String(apm.GenAIAttrToolType, "function"),
	))
}

// endToolSpan 失败时记失败类别（工具的分类错误，其余为 tool_error），⛔ 不记错误原文。
// 退回给模型改了再来的几类（apm.ToolReturnedErrorTypes）也照约定标出错：错误页按 error.type 把它们归到「调用方的问题」，
// AI 应用页按整次调用最终是否完成算出错
func endToolSpan(span trace.Span, err error) {
	if err != nil {
		kind := toolErrorType(err)
		span.SetAttributes(attribute.String(apm.AttrErrorType, kind))
		span.SetStatus(codes.Error, kind)
	}
	span.End()
}

func toolErrorType(err error) string {
	switch {
	case errors.Is(err, toolbase.ErrWithheld):
		return apm.ToolErrorWithheld
	case errors.Is(err, toolkit.ErrUnknownTool):
		return apm.ToolErrorUnknownTool
	case errors.Is(err, toolkit.ErrPermissionDenied):
		return apm.ToolErrorPermissionDenied
	case errors.Is(err, toolkit.ErrInvalidParams):
		return apm.ToolErrorInvalidParams
	case errors.Is(err, toolkit.ErrNotFound):
		return apm.ToolErrorNotFound
	case errors.Is(err, context.DeadlineExceeded):
		return string(llm.ErrKindTimeout)
	case errors.Is(err, context.Canceled):
		return string(llm.ErrKindCanceled)
	}
	return apm.ToolErrorOther
}

// runTracedTool 执行一次工具调用并记一段
func runTracedTool(ctx context.Context, tc *llm.ToolCall, run func(context.Context, *llm.ToolCall) (string, error)) (string, error) {
	ctx, span := startToolSpan(ctx, tc)
	out, err := run(ctx, tc)
	if err == nil {
		span.SetAttributes(attribute.Int(apm.AtlHyperAttrToolResultChars, utf8.RuneCountInString(out)))
	}
	endToolSpan(span, err)
	return out, err
}
