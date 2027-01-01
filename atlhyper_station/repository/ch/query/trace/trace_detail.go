// trace_detail.go 一条链路的全部段。

package trace

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_station/repository"
	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/model/apm"
	"AtlHyper/model/machine"
)

// GetTraceDetail 查询 Trace 详情（所有 Span）
func (r *traceRepository) GetTraceDetail(ctx context.Context, traceID string) (*apm.TraceDetail, error) {
	if traceID == "" {
		return nil, fmt.Errorf("traceID is required")
	}

	query := `
		SELECT Timestamp, TraceId, SpanId, ParentSpanId, SpanName, SpanKind,
		       ServiceName, Duration, StatusCode, StatusMessage,
		       SpanAttributes, ResourceAttributes, Events.Timestamp, Events.Name, Events.Attributes
		FROM otel_traces
		WHERE TraceId = ? AND Timestamp >= ? AND Timestamp <= ?
		ORDER BY Timestamp
	`

	from, to, err := traceWindow(ctx, r.client, traceID, time.Now())
	if err != nil {
		return nil, err
	}
	rows, err := r.client.Query(ctx, query, traceID, from, to)
	if err != nil {
		return nil, fmt.Errorf("get trace detail: %w", err)
	}
	defer rows.Close()

	var spans []apm.Span
	serviceSet := make(map[string]bool)

	for rows.Next() {
		var s apm.Span
		var spanAttrs map[string]string
		var resAttrs map[string]string
		var eventTimestamps []time.Time
		var eventNames []string
		var eventAttrs []map[string]string

		if err := rows.Scan(
			&s.Timestamp, &s.TraceId, &s.SpanId, &s.ParentSpanId,
			&s.SpanName, &s.SpanKind, &s.ServiceName, &s.Duration,
			&s.StatusCode, &s.StatusMessage,
			&spanAttrs, &resAttrs,
			&eventTimestamps, &eventNames, &eventAttrs,
		); err != nil {
			continue
		}

		s.DurationMs = parseDurationNanos(s.Duration)
		serviceSet[s.ServiceName] = true

		// 属性的新旧名字都认（apm/semconv.go）
		s.Operation = apm.OperationOf(s.SpanKind, s.SpanName, spanAttrs)
		s.HTTP = apm.HTTPOf(s.SpanKind, spanAttrs)
		s.DB = apm.DBOf(spanAttrs)
		s.RPC = apm.RPCOf(spanAttrs)
		s.Peer = apm.SpanPeerOf(s.SpanKind, spanAttrs)

		// 解析 Resource 属性
		s.Resource = apm.SpanResource{
			ServiceVersion:   apm.ResAttrServiceVersion.From(resAttrs),
			InstanceId:       apm.ResAttrServiceInstance.From(resAttrs),
			PodName:          apm.ResAttrK8sPod.From(resAttrs),
			NodeName:         apm.ResAttrK8sNode.From(resAttrs),
			DeploymentName:   apm.ResAttrK8sDeployment.From(resAttrs),
			NamespaceName:    apm.ResAttrK8sNamespace.From(resAttrs),
			ClusterName:      apm.ResAttrK8sCluster.From(resAttrs),
			ServiceNamespace: apm.ResAttrServiceNamespace.From(resAttrs),
			Environment:      apm.ResAttrEnvironment.From(resAttrs),
		}
		if machine.IsOutside(apm.ResAttrServiceNamespace.From(resAttrs)) {
			s.Resource.MachineName = apm.ResAttrHostName.From(resAttrs)
		}

		// 解析 Events
		for i := 0; i < len(eventNames) && i < len(eventTimestamps); i++ {
			evt := apm.SpanEvent{
				Timestamp: eventTimestamps[i],
				Name:      eventNames[i],
			}
			if i < len(eventAttrs) {
				evt.Attributes = eventAttrs[i]
			}
			s.Events = append(s.Events, evt)
		}

		// 从 Events 提取结构化错误信息
		for _, evt := range s.Events {
			if evt.Name == apm.EventNameException {
				s.Error = &apm.SpanError{
					Type:       evt.Attributes[apm.AttrExceptionType],
					Message:    evt.Attributes[apm.AttrExceptionMessage],
					Stacktrace: evt.Attributes[apm.AttrExceptionStacktrace],
				}
				break
			}
		}

		spans = append(spans, s)
	}

	if len(spans) == 0 {
		return nil, fmt.Errorf("%w: %s", repository.ErrTraceNotFound, traceID)
	}

	apm.AttachPeerServices(spans)

	// 错误证据链：用同 trace 带异常的日志（WARN 及以上）为没有异常事件的 Error span
	// 回填证据（见 trace_errors.go）。查询失败只损失增强信息，不影响详情。
	attachLogErrors(spans, r.queryTraceErrorLogs(ctx, traceID, from, to))

	// 计算整体 duration
	var maxDuration float64
	for _, s := range spans {
		if s.DurationMs > maxDuration {
			maxDuration = s.DurationMs
		}
	}

	detail := &apm.TraceDetail{
		TraceId:      traceID,
		DurationMs:   sqlpart.RoundTo(maxDuration, 2),
		ServiceCount: len(serviceSet),
		SpanCount:    len(spans),
		Spans:        apm.LayoutSpans(spans),
	}
	detail.DropGenAIEventContent() // 提示词与回答不经链路详情传出
	return detail, rows.Err()
}

// parseDurationNanos 将纳秒 Duration 转换为毫秒
func parseDurationNanos(nanos int64) float64 {
	return float64(nanos) / 1e6
}
