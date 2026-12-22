// metrics_node_history.go 节点历史的入口与 CPU、内存、磁盘三项；温度在 metrics_temperature.go，其余三项在 metrics_history.go。

package query

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"AtlHyper/common/logger"
	"AtlHyper/model_v3/metrics"
)

// GetNodeMetricsHistory 获取节点历史时序（按指标分组: cpu/memory/disk/temp/memPressure/diskIO/network，与 1 小时内的预聚合同一组；
// 另有 tempMax：温度每格里的最高值，与 temp（每格的平均）同一条查询）
//
// 时间粒度自动调整:
//   - ≤6h  → 1min  (最多 360 点)
//   - ≤24h → 5min  (最多 288 点)
//   - >24h → 15min
//
// 四个指标全部查询失败时返回错误（调用方据此显示「加载失败」而不是「暂无数据」）；
// 部分失败时返回其余指标并记告警。
func (r *metricsRepository) GetNodeMetricsHistory(ctx context.Context, nodeName string, since time.Duration) (map[string][]metrics.Point, error) {
	hostID := r.resolveHostID(ctx, nodeName)
	sec := sinceSeconds(since)
	intervalSec := historyIntervalSec(since)

	historyQueries := []struct {
		key string
		run func(ctx context.Context, hostID string, sinceSec int64, intervalSec int) ([]metrics.Point, error)
	}{
		{"cpu", r.queryCPUHistory},
		{"memory", r.queryMemoryHistory},
		{"disk", r.queryDiskHistory},
		{"temp", r.queryTempHistory}, // 同时带出 tempMax
		{"memPressure", r.queryMemPressureHistory},
		{"diskIO", r.queryDiskIOHistory},
		{"network", r.queryNetworkHistory},
	}

	// 并行查询 4 个指标
	type outcome struct {
		key    string
		points []metrics.Point
		peak   []metrics.Point // 只有温度有：每格里的最高值
		err    error
	}
	ch := make(chan outcome, len(historyQueries))
	var wg sync.WaitGroup
	for _, q := range historyQueries {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if q.key == "temp" {
				avg, peak, err := r.queryTempSeries(ctx, hostID, sec, intervalSec)
				ch <- outcome{key: q.key, points: avg, peak: peak, err: err}
				return
			}
			pts, err := q.run(ctx, hostID, sec, intervalSec)
			ch <- outcome{key: q.key, points: pts, err: err}
		}()
	}
	wg.Wait()
	close(ch)

	result := make(map[string][]metrics.Point, len(historyQueries))
	for _, q := range historyQueries {
		result[q.key] = []metrics.Point{}
	}
	result["tempMax"] = []metrics.Point{}
	var failed []string
	var errs []error
	for item := range ch {
		if item.err != nil {
			failed = append(failed, item.key)
			errs = append(errs, fmt.Errorf("%s: %w", item.key, item.err))
			continue
		}
		if item.points != nil {
			result[item.key] = item.points
		}
		if item.peak != nil {
			result["tempMax"] = item.peak
		}
	}
	if len(failed) == len(historyQueries) {
		return nil, fmt.Errorf("节点 %s 的历史查询全部失败: %w", nodeName, errors.Join(errs...))
	}
	if len(failed) > 0 {
		sort.Strings(failed)
		logger.Warn("节点历史查询部分失败，这几项曲线为空", "node", nodeName, "hostID", hostID,
			"失败", strings.Join(failed, ","), "err", errors.Join(errs...))
	}
	return result, nil
}

// queryCPUHistory 查询 CPU 使用率历史
//
// CPU 是 counter 类型 (node_cpu_seconds_total)，按 mode 分组后计算:
//
//	cpu_usage_pct = (1 - idle_delta / total_delta) * 100
func (r *metricsRepository) queryCPUHistory(ctx context.Context, ip string, sinceSec int64, intervalSec int) ([]metrics.Point, error) {
	skips := newScanSkips("queryCPUHistory")
	defer skips.report()
	query := fmt.Sprintf(`
		SELECT ts, 1 - sumIf(delta, mode = 'idle') / sum(delta) AS cpu_pct
		FROM (
			SELECT Attributes['mode'] AS mode,
			       toStartOfInterval(TimeUnix, INTERVAL %d SECOND) AS ts,
			       max(Value) - min(Value) AS delta
			FROM otel_metrics_sum
			WHERE MetricName = 'node_cpu_seconds_total'
			  AND ResourceAttributes['net.host.name'] = ?
			  AND TimeUnix >= now() - INTERVAL %d SECOND
			GROUP BY mode, Attributes['cpu'], ts
			HAVING delta > 0
		)
		GROUP BY ts
		HAVING sum(delta) > 0
		ORDER BY ts
	`, intervalSec, sinceSec)

	rows, err := r.client.Query(ctx, query, ip)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var points []metrics.Point
	for rows.Next() {
		var p metrics.Point
		if err := rows.Scan(&p.Timestamp, &p.Value); err != nil {
			skips.add(err)
			continue
		}
		p.Value = roundTo(clamp(p.Value*100, 0, 100), 2)
		points = append(points, p)
	}
	if points == nil {
		points = []metrics.Point{}
	}
	return points, rows.Err()
}

// queryMemoryHistory 查询内存使用率历史
//
// Gauge 类型: usage = (1 - available / total) * 100
func (r *metricsRepository) queryMemoryHistory(ctx context.Context, ip string, sinceSec int64, intervalSec int) ([]metrics.Point, error) {
	skips := newScanSkips("queryMemoryHistory")
	defer skips.report()
	query := fmt.Sprintf(`
		SELECT toStartOfInterval(TimeUnix, INTERVAL %d SECOND) AS ts,
		       (1 - avgIf(Value, MetricName = 'node_memory_MemAvailable_bytes') /
		            avgIf(Value, MetricName = 'node_memory_MemTotal_bytes')) * 100 AS mem_pct
		FROM otel_metrics_gauge
		WHERE MetricName IN ('node_memory_MemTotal_bytes', 'node_memory_MemAvailable_bytes')
		  AND ResourceAttributes['net.host.name'] = ?
		  AND TimeUnix >= now() - INTERVAL %d SECOND
		GROUP BY ts
		HAVING avgIf(Value, MetricName = 'node_memory_MemTotal_bytes') > 0
		ORDER BY ts
	`, intervalSec, sinceSec)

	rows, err := r.client.Query(ctx, query, ip)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var points []metrics.Point
	for rows.Next() {
		var p metrics.Point
		if err := rows.Scan(&p.Timestamp, &p.Value); err != nil {
			skips.add(err)
			continue
		}
		p.Value = roundTo(clamp(p.Value, 0, 100), 2)
		points = append(points, p)
	}
	if points == nil {
		points = []metrics.Point{}
	}
	return points, rows.Err()
}

// queryDiskHistory 查询磁盘使用率历史（根分区 /）
//
// Gauge 类型: usage = (1 - avail / total) * 100
func (r *metricsRepository) queryDiskHistory(ctx context.Context, ip string, sinceSec int64, intervalSec int) ([]metrics.Point, error) {
	skips := newScanSkips("queryDiskHistory")
	defer skips.report()
	query := fmt.Sprintf(`
		SELECT toStartOfInterval(TimeUnix, INTERVAL %d SECOND) AS ts,
		       (1 - avgIf(Value, MetricName = 'node_filesystem_avail_bytes') /
		            avgIf(Value, MetricName = 'node_filesystem_size_bytes')) * 100 AS disk_pct
		FROM otel_metrics_gauge
		WHERE MetricName IN ('node_filesystem_size_bytes', 'node_filesystem_avail_bytes')
		  AND ResourceAttributes['net.host.name'] = ?
		  AND Attributes['mountpoint'] = '/'
		  AND TimeUnix >= now() - INTERVAL %d SECOND
		GROUP BY ts
		HAVING avgIf(Value, MetricName = 'node_filesystem_size_bytes') > 0
		ORDER BY ts
	`, intervalSec, sinceSec)

	rows, err := r.client.Query(ctx, query, ip)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var points []metrics.Point
	for rows.Next() {
		var p metrics.Point
		if err := rows.Scan(&p.Timestamp, &p.Value); err != nil {
			skips.add(err)
			continue
		}
		p.Value = roundTo(clamp(p.Value, 0, 100), 2)
		points = append(points, p)
	}
	if points == nil {
		points = []metrics.Point{}
	}
	return points, rows.Err()
}
