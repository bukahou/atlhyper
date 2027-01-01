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

	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/common/logger"
	"AtlHyper/model/metrics"
)

// nodeSeries 一条查询带出来的几条曲线：键 → 各点
type nodeSeries = map[string][]metrics.Point

// nodeSpan 一台机器的一段时间
type nodeSpan struct {
	host     string
	from, to time.Time
}

// inNodeSpan 只看这台、这一段；参数是 nodeSpan.args 给的头三个
const inNodeSpan = "ResourceAttributes['net.host.name'] = ? AND TimeUnix >= ? AND TimeUnix < ?"

// args inNodeSpan 的参数，后面接这条查询自己的
func (s nodeSpan) args(more ...any) []any { return append([]any{s.host, s.from, s.to}, more...) }

// stepSec 每格多长
func (s nodeSpan) stepSec() int { return sqlpart.HistoryIntervalSec(s.to.Sub(s.from)) }

// one 只有一条曲线的查询
func one(key string, points []metrics.Point, err error) (nodeSeries, error) {
	return nodeSeries{key: points}, err
}

// GetNodeMetricsHistory 获取节点历史时序，与 1 小时内的预聚合同一组：cpu / memory / disk / temp / memPressure / diskIO / network，
// 其中 cpu 另拆成 cpuUser / cpuSystem / cpuIOWait / cpuOther（合起来就是 cpu），diskIO 拆成 diskRead / diskWrite，network 拆成 netRx / netTx；
// 另有 tempMax：温度每格里的最高值。拆开的与合起来的是同一条查询带出来的，不另扫
//
// 时间粒度自动调整:
//   - ≤6h  → 1min  (最多 360 点)
//   - ≤24h → 5min  (最多 288 点)
//   - >24h → 15min
//
// 看 from 到 to 这一段（不含 to）。
// 全部查询失败时返回错误（调用方据此显示「加载失败」而不是「暂无数据」）；
// 部分失败时返回其余指标并记告警。
func (r *metricsRepository) GetNodeMetricsHistory(ctx context.Context, nodeName string, from, to time.Time) (map[string][]metrics.Point, error) {
	span := nodeSpan{host: r.resolveHostID(ctx, nodeName), from: from, to: to}

	historyQueries := []struct {
		name string
		keys []string
		run  func() (nodeSeries, error)
	}{
		{"cpu", []string{"cpu", "cpuUser", "cpuSystem", "cpuIOWait", "cpuOther"}, func() (nodeSeries, error) { return r.queryCPUHistory(ctx, span) }},
		{"memory", []string{"memory"}, func() (nodeSeries, error) {
			points, err := r.queryMemoryHistory(ctx, span)
			return one("memory", points, err)
		}},
		{"disk", []string{"disk"}, func() (nodeSeries, error) {
			points, err := r.queryDiskHistory(ctx, span)
			return one("disk", points, err)
		}},
		{"temp", []string{"temp", "tempMax"}, func() (nodeSeries, error) {
			avg, peak, err := r.queryTempSeries(ctx, span)
			return nodeSeries{"temp": avg, "tempMax": peak}, err
		}},
		{"memPressure", []string{"memPressure"}, func() (nodeSeries, error) {
			points, err := r.queryMemPressureHistory(ctx, span)
			return one("memPressure", points, err)
		}},
		{"diskIO", []string{"diskIO", "diskRead", "diskWrite"}, func() (nodeSeries, error) { return r.queryDiskIOHistory(ctx, span) }},
		{"network", []string{"network", "netRx", "netTx"}, func() (nodeSeries, error) { return r.queryNetworkHistory(ctx, span) }},
	}

	type outcome struct {
		name   string
		series nodeSeries
		err    error
	}
	ch := make(chan outcome, len(historyQueries))
	var wg sync.WaitGroup
	for _, q := range historyQueries {
		wg.Go(func() {
			series, err := q.run()
			ch <- outcome{name: q.name, series: series, err: err}
		})
	}
	wg.Wait()
	close(ch)

	result := nodeSeries{}
	for _, q := range historyQueries {
		for _, key := range q.keys {
			result[key] = []metrics.Point{}
		}
	}
	var failed []string
	var errs []error
	for item := range ch {
		if item.err != nil {
			failed = append(failed, item.name)
			errs = append(errs, fmt.Errorf("%s: %w", item.name, item.err))
			continue
		}
		for key, points := range item.series {
			if points != nil {
				result[key] = points
			}
		}
	}
	if len(failed) == len(historyQueries) {
		return nil, fmt.Errorf("节点 %s 的历史查询全部失败: %w", nodeName, errors.Join(errs...))
	}
	if len(failed) > 0 {
		sort.Strings(failed)
		logger.Warn("节点历史查询部分失败，这几项曲线为空", "node", nodeName, "hostID", span.host,
			"失败", strings.Join(failed, ","), "err", errors.Join(errs...))
	}
	return result, nil
}

// cpuHistoryQuery 每格 CPU 用了多少、分别用在哪（counter 按 mode 取差，占全部 mode 的比例）；用了多少 = 1 − 空闲
func cpuHistoryQuery(intervalSec int) string {
	return fmt.Sprintf(`
		SELECT ts,
		       1 - sumIf(delta, mode = 'idle') / sum(delta) AS used_pct,
		       sumIf(delta, mode = 'user') / sum(delta) AS user_pct,
		       sumIf(delta, mode = 'system') / sum(delta) AS system_pct,
		       sumIf(delta, mode = 'iowait') / sum(delta) AS iowait_pct
		FROM (
			SELECT Attributes['mode'] AS mode,
			       toStartOfInterval(TimeUnix, INTERVAL %d SECOND) AS ts,
			       max(Value) - min(Value) AS delta
			FROM otel_metrics_sum
			WHERE MetricName = 'node_cpu_seconds_total'
			  AND `+inNodeSpan+`
			GROUP BY mode, Attributes['cpu'], ts
			HAVING delta > 0
		)
		GROUP BY ts
		HAVING sum(delta) > 0
		ORDER BY ts
	`, intervalSec)
}

// queryCPUHistory CPU 使用率历史，连同用在哪（百分比）
func (r *metricsRepository) queryCPUHistory(ctx context.Context, span nodeSpan) (nodeSeries, error) {
	split, err := r.scanHistoryColumns(ctx, "queryCPUHistory", cpuHistoryQuery(span.stepSec()), []string{"cpu", "cpuUser", "cpuSystem", "cpuIOWait"},
		func(v float64) float64 { return sqlpart.RoundTo(sqlpart.Clamp(v*100, 0, 100), 2) }, span.args()...)
	if err != nil {
		return nil, err
	}
	other := make([]metrics.Point, len(split["cpu"]))
	for i, p := range split["cpu"] {
		other[i] = metrics.Point{Timestamp: p.Timestamp, Value: metrics.CPUOtherPct(p.Value, split["cpuUser"][i].Value, split["cpuSystem"][i].Value, split["cpuIOWait"][i].Value)}
	}
	split["cpuOther"] = other
	return split, nil
}

// queryMemoryHistory 查询内存使用率历史
//
// Gauge 类型: usage = (1 - available / total) * 100
func (r *metricsRepository) queryMemoryHistory(ctx context.Context, span nodeSpan) ([]metrics.Point, error) {
	skips := sqlpart.NewScanSkips("queryMemoryHistory")
	defer skips.Report()
	query := fmt.Sprintf(`
		SELECT toStartOfInterval(TimeUnix, INTERVAL %d SECOND) AS ts,
		       (1 - avgIf(Value, MetricName = 'node_memory_MemAvailable_bytes') /
		            avgIf(Value, MetricName = 'node_memory_MemTotal_bytes')) * 100 AS mem_pct
		FROM otel_metrics_gauge
		WHERE MetricName IN ('node_memory_MemTotal_bytes', 'node_memory_MemAvailable_bytes')
		  AND `+inNodeSpan+`
		GROUP BY ts
		HAVING avgIf(Value, MetricName = 'node_memory_MemTotal_bytes') > 0
		ORDER BY ts
	`, span.stepSec())

	rows, err := r.client.Query(ctx, query, span.args()...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var points []metrics.Point
	for rows.Next() {
		var p metrics.Point
		if err := rows.Scan(&p.Timestamp, &p.Value); err != nil {
			skips.Add(err)
			continue
		}
		p.Value = sqlpart.RoundTo(sqlpart.Clamp(p.Value, 0, 100), 2)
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
func (r *metricsRepository) queryDiskHistory(ctx context.Context, span nodeSpan) ([]metrics.Point, error) {
	skips := sqlpart.NewScanSkips("queryDiskHistory")
	defer skips.Report()
	query := fmt.Sprintf(`
		SELECT toStartOfInterval(TimeUnix, INTERVAL %d SECOND) AS ts,
		       (1 - avgIf(Value, MetricName = 'node_filesystem_avail_bytes') /
		            avgIf(Value, MetricName = 'node_filesystem_size_bytes')) * 100 AS disk_pct
		FROM otel_metrics_gauge
		WHERE MetricName IN ('node_filesystem_size_bytes', 'node_filesystem_avail_bytes')
		  AND `+inNodeSpan+`
		  AND Attributes['mountpoint'] = '/'
		GROUP BY ts
		HAVING avgIf(Value, MetricName = 'node_filesystem_size_bytes') > 0
		ORDER BY ts
	`, span.stepSec())

	rows, err := r.client.Query(ctx, query, span.args()...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var points []metrics.Point
	for rows.Next() {
		var p metrics.Point
		if err := rows.Scan(&p.Timestamp, &p.Value); err != nil {
			skips.Add(err)
			continue
		}
		p.Value = sqlpart.RoundTo(sqlpart.Clamp(p.Value, 0, 100), 2)
		points = append(points, p)
	}
	if points == nil {
		points = []metrics.Point{}
	}
	return points, rows.Err()
}
