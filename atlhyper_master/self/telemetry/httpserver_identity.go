package telemetry

import (
	"context"
	"slices"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/embedded"
)

// omittedRequestAttrs 收请求一侧的段里不记的属性（唯一的一份）：客户端地址（TCP 对端与 X-Forwarded-For）与 UA 能认出具体的人，
// 而链路属性能读的人比审计宽（审计里另记着地址与操作人）。url.path 照记：实际路径里的是对象名，属于集群的形状
var omittedRequestAttrs = []attribute.Key{
	semconv.ClientAddressKey,
	semconv.NetworkPeerAddressKey,
	semconv.NetworkPeerPortKey,
	semconv.UserAgentOriginalKey,
}

// requestTracerProvider 交给 otelhttp 的 TracerProvider：起段时去掉 omittedRequestAttrs，其余照原样交给全局的 TracerProvider。
// 每次起段时才取全局的（与 otelhttp 不配 TracerProvider 时一样）：入口在装导出之前建好，也会用上之后装的
type requestTracerProvider struct{ embedded.TracerProvider }

func (requestTracerProvider) Tracer(name string, opts ...trace.TracerOption) trace.Tracer {
	return requestTracer{name: name, opts: opts}
}

type requestTracer struct {
	embedded.Tracer
	name string
	opts []trace.TracerOption
}

func (t requestTracer) Start(ctx context.Context, spanName string, opts ...trace.SpanStartOption) (context.Context, trace.Span) {
	return otel.GetTracerProvider().Tracer(t.name, t.opts...).Start(ctx, spanName, withoutOmittedAttrs(opts)...)
}

// withoutOmittedAttrs 按起段选项重建一份，去掉 omittedRequestAttrs；时刻、关联、新根、段类型照原样
func withoutOmittedAttrs(opts []trace.SpanStartOption) []trace.SpanStartOption {
	cfg := trace.NewSpanStartConfig(opts...)
	attrs := slices.DeleteFunc(slices.Clone(cfg.Attributes()), func(kv attribute.KeyValue) bool {
		return slices.Contains(omittedRequestAttrs, kv.Key)
	})
	out := []trace.SpanStartOption{trace.WithAttributes(attrs...), trace.WithSpanKind(cfg.SpanKind()), trace.WithLinks(cfg.Links()...)}
	if ts := cfg.Timestamp(); !ts.IsZero() {
		out = append(out, trace.WithTimestamp(ts))
	}
	if cfg.NewRoot() {
		out = append(out, trace.WithNewRoot())
	}
	return out
}
