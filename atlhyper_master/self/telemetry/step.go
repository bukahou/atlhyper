package telemetry

import (
	"context"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"

	"AtlHyper/common/logger"
)

var stepTracer = otel.Tracer("AtlHyper/gateway")

// Step 处理一个请求时主控自己做的一步（如把数据组装成页面要的样子），单记一段：等 Agent 与自己算各花多久分得开。
// name 是固定的说法，⛔ 不带对象名与查询条件；done 收尾，出错只标出错、不记原文；看的人走了、停机时的取消不算出错
func Step(ctx context.Context, name string) (_ context.Context, done func(error)) {
	ctx, span := stepTracer.Start(ctx, name)
	return ctx, func(err error) {
		if err != nil && !logger.Canceled(err) {
			span.SetStatus(codes.Error, "")
		}
		span.End()
	}
}
