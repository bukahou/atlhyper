package llm

import (
	"context"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"AtlHyper/model_v3/apm"
)

// TracerName 大模型链路的作用域名
const TracerName = "AtlHyper/atlhyper_master_v2/ai"

// genaiProviderNames 本项目的提供商 → 大模型约定的 gen_ai.provider.name（约定里没有的照原名）
var genaiProviderNames = map[string]string{
	"anthropic": "anthropic",
	"openai":    "openai",
	"gemini":    "gcp.gemini",
	"bedrock":   "aws.bedrock",
	"ollama":    "ollama",
}

// GenAIProviderName 提供商在链路里的名字
func GenAIProviderName(provider string) string {
	if name, ok := genaiProviderNames[provider]; ok {
		return name
	}
	return provider
}

// tracedClient 每次问模型记一段 chat（OpenTelemetry 大模型约定）：用量、停止原因、失败类别。
// 五家共用这一处（G11：通用的契约在通用层），各家适配层不各自埋点。
// 没有配置导出时全局的 tracer 是空实现，段不会被记录
type tracedClient struct {
	inner    LLMClient
	tracer   trace.Tracer
	provider string
	model    string
}

func instrument(c LLMClient, cfg Config) LLMClient {
	return &tracedClient{inner: c, tracer: otel.Tracer(TracerName), provider: GenAIProviderName(cfg.Provider), model: cfg.Model}
}

func (c *tracedClient) Close() error { return c.inner.Close() }

// Unwrap 去掉公共层的埋点，拿到提供商自己的客户端（核对注册的测试用）
func Unwrap(c LLMClient) LLMClient {
	if t, ok := c.(*tracedClient); ok {
		return t.inner
	}
	return c
}

// ChatStream 段从发请求开始，到流以完成或错误收尾（或调用方取消）为止
func (c *tracedClient) ChatStream(ctx context.Context, req *Request) (<-chan *Chunk, error) {
	ctx, span := c.tracer.Start(ctx, apm.GenAIOpChat+" "+c.model, trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(
			attribute.String(apm.GenAIAttrOperationName, apm.GenAIOpChat),
			attribute.String(apm.GenAIAttrProviderName, c.provider),
			attribute.String(apm.GenAIAttrRequestModel, c.model),
		))
	stream, err := c.inner.ChatStream(ctx, req)
	if err != nil {
		endFailed(span, err, nil)
		return nil, err
	}
	out := make(chan *Chunk, cap(stream))
	go c.relay(ctx, span, stream, out)
	return out, nil
}

// relay 原样转发，看到收尾的那一块时记下用量与结果。调用方取消后不再转发（与适配层同一个约定，不阻塞）
func (c *tracedClient) relay(ctx context.Context, span trace.Span, in <-chan *Chunk, out chan<- *Chunk) {
	defer close(out)
	first := true // 第一块回答（文字或工具调用）到达时记一个段事件：首个 token 时间
	calledTools := false
	for {
		select {
		case <-ctx.Done():
			// 被打断的也记账：适配层收到取消后会留下带已知用量的一块再关通道
			usage := DrainUsage(in, drainAfterCancel)
			endFailed(span, ctx.Err(), usage)
			select {
			case out <- &Chunk{Type: ChunkError, Error: ctx.Err(), Usage: usage}:
			default:
			}
			return
		case chunk, ok := <-in:
			if !ok {
				// 适配层收到取消就关通道：按取消算；否则是没收尾就结束了
				if err := ctx.Err(); err != nil {
					endFailed(span, err, nil)
				} else {
					endFailed(span, ErrStreamIncomplete, nil)
				}
				return
			}
			// 收尾的一块先结束段再转发：调用方读到流结束时段已经记下，段的时长也不含调用方处理最后一块的时间
			switch chunk.Type {
			case ChunkDone:
				if err := StopProblem(calledTools, chunk.FinishReason); err != nil {
					// 读流时同一条规则判成中断：段也记失败，原样转发（由 ReadStream 报出）
					endFailed(span, err, chunk.Usage)
					SendChunk(ctx, out, chunk)
					return
				}
				setUsage(span, chunk.Usage)
				if chunk.FinishReason != "" {
					span.SetAttributes(attribute.StringSlice(apm.GenAIAttrFinishReasons, []string{string(chunk.FinishReason)}))
				}
				span.End()
				SendChunk(ctx, out, chunk)
				return
			case ChunkError:
				endFailed(span, chunk.Error, chunk.Usage)
				SendChunk(ctx, out, chunk)
				return
			}
			if chunk.Type == ChunkToolCall {
				calledTools = true
			}
			if first && (chunk.Type == ChunkText || chunk.Type == ChunkToolCall) {
				span.AddEvent(apm.AtlHyperEventFirstChunk)
				first = false
			}
			if !SendChunk(ctx, out, chunk) {
				endFailed(span, ctx.Err(), nil)
				return
			}
		}
	}
}

// setUsage 用量五个数（输入含缓存，推理是输出里的一部分）
func setUsage(span trace.Span, u *Usage) {
	if u == nil {
		return
	}
	span.SetAttributes(
		attribute.Int(apm.GenAIAttrInputTokens, u.InputTokens),
		attribute.Int(apm.GenAIAttrOutputTokens, u.OutputTokens),
		attribute.Int(apm.GenAIAttrCacheReadInputTokens, u.CacheReadInputTokens),
		attribute.Int(apm.GenAIAttrCacheCreationInputTokens, u.CacheCreationInputTokens),
		attribute.Int(apm.GenAIAttrReasoningOutputTokens, u.ReasoningOutputTokens),
	)
}

// endFailed 失败的段：error.type 记失败类别（枚举值），⛔ 不记错误原文（可能带提供商的响应片段）。失败前已知的用量照记
func endFailed(span trace.Span, err error, usage *Usage) {
	setUsage(span, usage)
	kind := Classify(err)
	if kind == "" {
		kind = ErrKindUnknown
	}
	span.SetAttributes(attribute.String(apm.AttrErrorType, string(kind)))
	span.SetStatus(codes.Error, string(kind))
	span.End()
}

// drainAfterCancel 取消后最多等适配层这么久（它收到取消就关通道，HTTP 请求随取消中断）
const drainAfterCancel = 2 * time.Second

// DrainUsage 取消之后读完流里剩下的块（最多等 wait），返回最后带着的用量；没有时为 nil
func DrainUsage(in <-chan *Chunk, wait time.Duration) *Usage {
	var usage *Usage
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		select {
		case chunk, ok := <-in:
			if !ok {
				return usage
			}
			if chunk != nil && chunk.Usage != nil {
				usage = chunk.Usage
			}
		case <-timer.C:
			return usage
		}
	}
}
