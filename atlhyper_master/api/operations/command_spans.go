package operations

import (
	"cmp"
	"context"
	"errors"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"AtlHyper/atlhyper_master/intake/mq"
	"AtlHyper/model/apm"
	"AtlHyper/model/command"
)

var tracer = otel.Tracer("AtlHyper/commands")

// visibleWait 在 Agent 上等 ClickHouse 空位超过这么久才单记一段
const visibleWait = 5 * time.Millisecond

// recordSpans 一条等结果的指令在请求的链路里记成几段：queue（从入队到被 Agent 取走）、execute（从取走到结果回来），
// execute 下面是 Agent 依次发的查询，等空位的另记一段。时刻按主控的钟；Agent 只报时长，它的钟准不准不影响。
// 段名是固定的说法加动作名，⛔ 不带目标、条件与语句。不在链路里的（后台任务）不记
func (s *CommandService) recordSpans(ctx context.Context, cmdID, action string, params map[string]any, queuedAt time.Time, res *command.Result, waitErr error) {
	if !trace.SpanFromContext(ctx).IsRecording() {
		return
	}
	end := time.Now()
	name := command.QueryName(action, params)
	attrs := trace.WithAttributes(attribute.String(apm.AtlHyperAttrCommandAction, action))
	failure := failureKind(res, waitErr)
	var takenAt time.Time
	if st, err := s.bus.GetCommandStatus(cmdID); err == nil && st != nil && st.StartedAt != nil {
		takenAt = *st.StartedAt
	}
	_, queue := tracer.Start(ctx, "queue "+name, trace.WithTimestamp(queuedAt), attrs)
	if takenAt.IsZero() { // 没被取走
		endSpan(queue, end, failure)
		return
	}
	endSpan(queue, takenAt, "")
	ctx, execute := tracer.Start(ctx, "execute "+name, trace.WithTimestamp(takenAt), attrs)
	defer func() { endSpan(execute, end, failure) }()
	if res == nil || res.Timing == nil {
		return
	}
	until := func(t time.Time) time.Time { // 不超出 execute 这一段
		if t.After(end) {
			return end
		}
		return t
	}
	for _, q := range res.Timing.Queries {
		asked := takenAt.Add(q.Offset)
		sent := asked.Add(q.Wait)
		if q.Wait >= visibleWait {
			_, wait := tracer.Start(ctx, "wait clickhouse", trace.WithTimestamp(until(asked)))
			wait.End(trace.WithTimestamp(until(sent)))
		}
		if q.Failed && q.Run == 0 {
			continue // 没等到空位，没有发出
		}
		spanName := q.Operation
		if q.Table != "" {
			spanName += " " + q.Table
		}
		// 这条查询是 Agent 发的，不是主控自己调的数据库：记成内部的段，依赖图上不会多出一条主控 → ClickHouse
		_, query := tracer.Start(ctx, cmp.Or(spanName, "query clickhouse"), trace.WithTimestamp(until(sent)), trace.WithSpanKind(trace.SpanKindInternal),
			trace.WithAttributes(attribute.String(apm.AttrDBSystem.Name, "clickhouse"), attribute.String(apm.AttrDBOperation.Name, q.Operation),
				attribute.String(apm.AttrDBCollection.Name, q.Table)))
		kind := ""
		if q.Failed {
			kind = command.CodeFailed
		}
		endSpan(query, until(sent.Add(q.Run)), kind)
	}
}

// endSpan failure 为空是成功；等的人走了（waitCanceled）只记原因，不算出错
func endSpan(span trace.Span, at time.Time, failure string) {
	if failure != "" {
		span.SetAttributes(attribute.String(apm.AttrErrorType, failure))
	}
	if failure != "" && failure != waitCanceled {
		span.SetStatus(codes.Error, failure)
	}
	span.End(trace.WithTimestamp(at))
}

// waitCanceled 等的人走了（请求被对方断开、停机）
const waitCanceled = "canceled"

// failureKind 等的结果算哪种失败；成功为空串
func failureKind(res *command.Result, err error) string {
	switch {
	case errors.Is(err, mq.ErrNotDelivered):
		return "not_delivered"
	case errors.Is(err, mq.ErrWaitTimeout), errors.Is(err, context.DeadlineExceeded):
		return command.CodeTimeout
	case errors.Is(err, mq.ErrWithdrawn):
		return command.StatusRevoked
	case errors.Is(err, context.Canceled):
		return waitCanceled
	case err != nil:
		return command.CodeFailed
	case res != nil && !res.Success:
		return cmp.Or(res.Code, command.CodeFailed)
	}
	return ""
}
