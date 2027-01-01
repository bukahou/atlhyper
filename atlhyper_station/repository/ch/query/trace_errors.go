package query

import (
	"context"
	"time"

	logquery "AtlHyper/atlhyper_station/repository/ch/query/log"
	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/model/apm"
)

// trace_errors.go — 错误证据链回填
//
// 背景（2026-08-28 register 500）：connect-go 等框架的 Error span 常常
// 既没有 exception 事件也没有 StatusMessage，异常详情只存在于**同 trace
// 的 ERROR 日志属性**里 —— 且往往在上游服务（BFF/网关）手里，而排查者
// 点开的是下游报错服务的 span。此处把日志证据回填到 span 上并标注来源，
// 让任何一个 Error span 都能回答「哪一层、什么异常、什么消息」。

// traceErrorLog 一条候选证据日志（仅取回填需要的字段）
type traceErrorLog struct {
	Timestamp   time.Time
	SpanId      string
	ServiceName string
	Body        string
	Attributes  map[string]string
}

func (l *traceErrorLog) hasException() bool {
	return l.Attributes[apm.AttrExceptionMessage] != "" || l.Attributes[apm.AttrExceptionType] != ""
}

// attachLogErrors 按证据优先级为每个 Error span 填充 SpanError：
//
//	span_event（Events 里的 exception，已由 GetTraceDetail 解析）
//	  > log_record（同一段的日志记录：SpanId 相同、带 exception.*；类型、消息、堆栈都取）
//	  > status_message（span 自带）
//	  > trace_log（同服务日志 > 跨服务日志，只作旁证）
//
// 跨服务日志作为最后手段是有意的：下游 span 的错误详情往往只在上游
// 日志里，宁可给出标注了来源的跨服务证据，也不留一句空白。
func attachLogErrors(spans []apm.Span, logs []traceErrorLog) {
	// 候选证据：只有含 exception 字段的日志才算
	var evidence []traceErrorLog
	for _, l := range logs {
		if l.hasException() {
			evidence = append(evidence, l)
		}
	}

	for i := range spans {
		s := &spans[i]
		if s.StatusCode != apm.StatusCodeError {
			continue
		}
		// 1. span 自带 exception 事件（GetTraceDetail 已填）—— 只补 Source
		if s.Error != nil {
			if s.Error.Source == "" {
				s.Error.Source = apm.ErrorSourceSpanEvent
			}
			continue
		}
		// 2. 同一段的日志记录（按时间最早的一条）
		if l := sameSpanLog(evidence, s.SpanId); l != nil {
			s.Error = &apm.SpanError{
				Type:       l.Attributes[apm.AttrExceptionType],
				Message:    l.Attributes[apm.AttrExceptionMessage],
				Stacktrace: l.Attributes[apm.AttrExceptionStacktrace],
				Source:     apm.ErrorSourceLogRecord,
			}
			continue
		}
		// 3. StatusMessage
		if s.StatusMessage != "" {
			s.Error = &apm.SpanError{
				Message: s.StatusMessage,
				Source:  apm.ErrorSourceStatusMessage,
			}
			continue
		}
		// 4. trace 里别的日志：同服务 > 跨服务
		var best *traceErrorLog
		bestRank := 99
		for j := range evidence {
			l := &evidence[j]
			rank := 3
			if l.ServiceName == s.ServiceName {
				rank = 2
			}
			if rank < bestRank {
				best, bestRank = l, rank
			}
		}
		if best != nil {
			s.Error = &apm.SpanError{
				Type:          best.Attributes[apm.AttrExceptionType],
				Message:       best.Attributes[apm.AttrExceptionMessage],
				Source:        apm.ErrorSourceTraceLog,
				SourceService: best.ServiceName,
			}
		}
	}
}

// sameSpanLog 同一段的第一条带异常的日志记录（日志已按时间排好）；没有为 nil
func sameSpanLog(evidence []traceErrorLog, spanID string) *traceErrorLog {
	if spanID == "" {
		return nil
	}
	for j := range evidence {
		if evidence[j].SpanId == spanID {
			return &evidence[j]
		}
	}
	return nil
}

// logExceptionCondition 带异常属性的日志（exception.type 或 exception.message）：只看属性，⛔ 不看日志正文。先按键整块跳过（hasKey）
var logExceptionCondition = "(" + hasKey("LogAttributes", apm.AttrExceptionType) + " OR " + hasKey("LogAttributes", apm.AttrExceptionMessage) + ") AND " +
	"(LogAttributes[" + sqlpart.SQLString(apm.AttrExceptionType) + "] != '' OR LogAttributes[" + sqlpart.SQLString(apm.AttrExceptionMessage) + "] != '')"

// traceErrorLogsQuery 一条 trace 里带异常的应用日志（logquery.LogOfService）：WARN 及以上（logquery.LogExceptionLevelCondition）、带 exception.*（logExceptionCondition），
// 按链路的时间段（traceWindow）裁剪
var traceErrorLogsQuery = `
		SELECT Timestamp, SpanId, ServiceName, Body, LogAttributes
		FROM otel_logs
		WHERE TraceId = ? AND Timestamp >= ? AND Timestamp <= ? AND ` + logquery.LogOfService + ` AND ` + logquery.LogExceptionLevelCondition + ` AND ` + logExceptionCondition + `
		ORDER BY Timestamp
		LIMIT 50
	`

// queryTraceErrorLogs 拉取一条 trace 在 [from, to] 里带异常的日志（证据候选）。
// 失败时返回空切片而非错误 —— 证据链是增强信息，不应让整个详情查询失败。
func (r *traceRepository) queryTraceErrorLogs(ctx context.Context, traceID string, from, to time.Time) []traceErrorLog {
	skips := sqlpart.NewScanSkips("queryTraceErrorLogs")
	defer skips.Report()
	rows, err := r.client.Query(ctx, traceErrorLogsQuery, traceID, from, to)
	if err != nil {
		return nil
	}
	defer rows.Close()

	var logs []traceErrorLog
	for rows.Next() {
		var l traceErrorLog
		if err := rows.Scan(&l.Timestamp, &l.SpanId, &l.ServiceName, &l.Body, &l.Attributes); err != nil {
			skips.Add(err)
			continue
		}
		logs = append(logs, l)
	}
	return logs
}
