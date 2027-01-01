// metrics_series.go 单个指标的时序：gauge 取平均，counter 算速率。

package query

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/model/metrics"
)

// =============================================================================
// 时序查询
// =============================================================================

// queryGaugeSeries gauge 指标时序查询
func (r *metricsRepository) queryGaugeSeries(ctx context.Context, ip, metric string, since int64) ([]metrics.Point, error) {
	query := fmt.Sprintf(`
		SELECT toStartOfInterval(TimeUnix, INTERVAL 60 SECOND) AS ts,
		       avg(Value) AS val
		FROM otel_metrics_gauge
		WHERE MetricName = ?
		  AND ResourceAttributes['net.host.name'] = ?
		  AND TimeUnix >= now() - INTERVAL %d SECOND
		GROUP BY ts
		ORDER BY ts
	`, since)

	rows, err := r.client.Query(ctx, query, metric, ip)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var points []metrics.Point
	for rows.Next() {
		var p metrics.Point
		if err := rows.Scan(&p.Timestamp, &p.Value); err != nil {
			return nil, err
		}
		points = append(points, p)
	}
	if points == nil {
		points = []metrics.Point{}
	}
	return points, rows.Err()
}

// queryCounterSeries counter 指标时序查询（Go 侧计算 rate）
func (r *metricsRepository) queryCounterSeries(ctx context.Context, ip, metric string, since int64) ([]metrics.Point, error) {
	query := fmt.Sprintf(`
		SELECT TimeUnix, Value
		FROM otel_metrics_sum
		WHERE MetricName = ?
		  AND ResourceAttributes['net.host.name'] = ?
		  AND TimeUnix >= now() - INTERVAL %d SECOND
		ORDER BY TimeUnix
	`, since)

	rows, err := r.client.Query(ctx, query, metric, ip)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var raw []rawPoint
	for rows.Next() {
		var p rawPoint
		if err := rows.Scan(&p.Time, &p.Value); err != nil {
			return nil, err
		}
		raw = append(raw, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	result := computeRateSeries(raw)
	if result == nil {
		result = []metrics.Point{}
	}
	return result, nil
}

// isCounterMetric 判断是否 counter 类型指标
func isCounterMetric(metric string) bool {
	counterMetrics := map[string]bool{
		"node_cpu_seconds_total":            true,
		"node_disk_read_bytes_total":        true,
		"node_disk_written_bytes_total":     true,
		"node_disk_reads_completed_total":   true,
		"node_disk_writes_completed_total":  true,
		"node_disk_io_time_seconds_total":   true,
		"node_network_receive_bytes_total":  true,
		"node_network_transmit_bytes_total": true,
		"node_softnet_dropped_total":        true,
		"node_softnet_times_squeezed_total": true,
	}
	return counterMetrics[metric]
}

// rawPoint ClickHouse 原始时序数据点（用于 rate 计算）
type rawPoint struct {
	Time  time.Time
	Value float64
}

// computeRateSeries 从累积 counter 序列计算逐点速率
//
// 对于 ClickHouse otel_metrics_sum 表中的 counter 类型指标（如 CPU seconds、网络字节数），
// 需要将累积值转换为每秒速率。
//
// 处理 counter reset: 如果后一个值小于前一个值，视为计数器重置，使用后一个值作为增量。
func computeRateSeries(points []rawPoint) []metrics.Point {
	if len(points) < 2 {
		return nil
	}
	result := make([]metrics.Point, 0, len(points)-1)
	for i := 1; i < len(points); i++ {
		dt := points[i].Time.Sub(points[i-1].Time).Seconds()
		if dt <= 0 {
			continue
		}
		delta := points[i].Value - points[i-1].Value
		if delta < 0 {
			delta = points[i].Value // counter reset
		}
		result = append(result, metrics.Point{
			Timestamp: points[i].Time,
			Value:     delta / dt,
		})
	}
	return result
}
