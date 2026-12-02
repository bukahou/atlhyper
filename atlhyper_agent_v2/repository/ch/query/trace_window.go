package query

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_agent_v2/sdk"
)

const (
	// traceWindowPad 链路起止时间前后各放宽一点：索引表按写入批次取最早 / 最晚，晚到的 span 可能稍落在外面
	traceWindowPad = time.Minute
	// traceRetention 查不到起止时间时退回的范围（与 otel_traces 的保留期一致）
	traceRetention = 7 * 24 * time.Hour
)

// traceIDWindowQuery TraceId 时间索引表（OTel ClickHouse 导出器的物化视图写入）
const traceIDWindowQuery = `SELECT min(Start), max(End) FROM otel_traces_trace_id_ts WHERE TraceId = ?`

// traceWindow 一条链路所在的时间段。按 TraceId 取 span 的查询都带上它，ClickHouse 才能按时间裁剪，不用扫整个保留期。
// 索引表里没有这条链路时退回最近的保留期
func traceWindow(ctx context.Context, client sdk.ClickHouseClient, traceID string, now time.Time) (time.Time, time.Time, error) {
	var start, end time.Time
	if err := client.QueryRow(ctx, traceIDWindowQuery, traceID).Scan(&start, &end); err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("查链路的起止时间: %w", err)
	}
	from, to := windowOf(start, end, now)
	return from, to, nil
}

// windowOf 索引表给的起止时间 → 查询的时间段；没有这条链路（min / max 给的是零时刻）时退回最近的保留期
func windowOf(start, end, now time.Time) (time.Time, time.Time) {
	if start.Unix() <= 0 || end.Before(start) {
		return now.Add(-traceRetention), now
	}
	return start.Add(-traceWindowPad), end.Add(traceWindowPad)
}
