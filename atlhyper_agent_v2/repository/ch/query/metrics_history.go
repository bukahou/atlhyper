package query

import (
	"context"
	"fmt"
	"strings"
	"time"

	"AtlHyper/model_v3/metrics"
)

// 节点历史里与 1 小时内预聚合同一口径的三项：内存压力（PSI 内存 some）、主磁盘读 + 写、在用网卡收 + 发（不算 lo）。
// 每项一条按时间桶聚合的查询，带主机、时间窗与行数上限。

// maxNodeHistoryPoints 一项历史最多读多少个时间桶（7 天按 15 分钟一桶是 672 个）
const maxNodeHistoryPoints = 5000

// mountedFilesystemCondition 已挂载在这台机器自己的盘上的文件系统（哪些不算见 metrics.NotLocalFSTypes：内存盘、容器的叠加层、网络盘……）。
// 节点的分区（实时）、主磁盘挑选、容量、告警条件「磁盘」的回放都按这一批分区
var mountedFilesystemCondition = `Attributes['fstype'] NOT IN ('` + strings.Join(metrics.NotLocalFSTypes(), `', '`) + `')` +
	` AND NOT startsWith(Attributes['fstype'], '` + metrics.LocalFSExcludedPrefix + `') AND Attributes['mountpoint'] != ''`

// historyIntervalSec 节点历史每格多长：≤6h 1 分钟（最多 360 格），≤24h 5 分钟（288 格），更长 15 分钟
func historyIntervalSec(since time.Duration) int {
	switch {
	case since > 24*time.Hour:
		return 900
	case since > 6*time.Hour:
		return 300
	}
	return 60
}

// diskFullestHistoryQuery 每格里各已挂载分区（与实时读数同一批）已用比例的最大值：
// 先按分区算这一格的平均（同一格里的容量与剩余配对），再取最满的那个
func diskFullestHistoryQuery(intervalSec int, sinceSec int64) string {
	return fmt.Sprintf(`
		SELECT ts, max(pct) AS fullest
		FROM (
			SELECT toStartOfInterval(TimeUnix, INTERVAL %d SECOND) AS ts,
			       Attributes['mountpoint'] AS mp,
			       Attributes['device'] AS dev,
			       avgIf(Value, MetricName = 'node_filesystem_size_bytes') AS total,
			       avgIf(Value, MetricName = 'node_filesystem_avail_bytes') AS avail,
			       countIf(MetricName = 'node_filesystem_avail_bytes') AS n_avail,
			       (1 - avail / total) * 100 AS pct
			FROM otel_metrics_gauge
			WHERE MetricName IN ('node_filesystem_size_bytes', 'node_filesystem_avail_bytes')
			  AND ResourceAttributes['net.host.name'] = ?
			  AND TimeUnix >= now() - INTERVAL %d SECOND
			  AND `+mountedFilesystemCondition+`
			GROUP BY ts, mp, dev
			HAVING total > 0 AND n_avail > 0
		)
		GROUP BY ts
		ORDER BY ts
		LIMIT %d`, intervalSec, sinceSec, maxNodeHistoryPoints)
}

// memPressureHistoryQuery 每桶「有进程在等内存」的时间占比（PSI memory some 的秒数计数器的速率）
func memPressureHistoryQuery(intervalSec int, sinceSec int64) string {
	return fmt.Sprintf(`
		SELECT toStartOfInterval(TimeUnix, INTERVAL %d SECOND) AS ts, `+CounterRateExpr+` AS rate
		FROM otel_metrics_sum
		WHERE MetricName = 'node_pressure_memory_waiting_seconds_total'
		  AND ResourceAttributes['net.host.name'] = ?
		  AND TimeUnix >= now() - INTERVAL %d SECOND
		GROUP BY ts
		HAVING `+TwoSamples+`
		ORDER BY ts
		LIMIT %d`, intervalSec, sinceSec, maxNodeHistoryPoints)
}

// diskIOHistoryQuery 每桶一块盘读与写各自的字节速率（device 是整盘的块设备名）
func diskIOHistoryQuery(intervalSec int, sinceSec int64) string {
	return fmt.Sprintf(`
		SELECT ts, sumIf(rate, MetricName = 'node_disk_read_bytes_total') AS read_bps, sumIf(rate, MetricName = 'node_disk_written_bytes_total') AS write_bps
		FROM (
			SELECT toStartOfInterval(TimeUnix, INTERVAL %d SECOND) AS ts, MetricName, `+CounterRateExpr+` AS rate
			FROM otel_metrics_sum
			WHERE MetricName IN ('node_disk_read_bytes_total', 'node_disk_written_bytes_total')
			  AND ResourceAttributes['net.host.name'] = ?
			  AND Attributes['device'] = ?
			  AND TimeUnix >= now() - INTERVAL %d SECOND
			GROUP BY ts, MetricName
			HAVING `+TwoSamples+`
		)
		GROUP BY ts
		ORDER BY ts
		LIMIT %d`, intervalSec, sinceSec, maxNodeHistoryPoints)
}

// networkHistoryQuery 每桶各网卡（不算 lo）收与发各自的字节速率之和；没在用的网卡没有流量，不另判
func networkHistoryQuery(intervalSec int, sinceSec int64) string {
	return fmt.Sprintf(`
		SELECT ts, sumIf(rate, MetricName = 'node_network_receive_bytes_total') AS rx_bps, sumIf(rate, MetricName = 'node_network_transmit_bytes_total') AS tx_bps
		FROM (
			SELECT toStartOfInterval(TimeUnix, INTERVAL %d SECOND) AS ts, Attributes['device'] AS dev, MetricName, `+CounterRateExpr+` AS rate
			FROM otel_metrics_sum
			WHERE MetricName IN ('node_network_receive_bytes_total', 'node_network_transmit_bytes_total')
			  AND ResourceAttributes['net.host.name'] = ?
			  AND Attributes['device'] != 'lo'
			  AND TimeUnix >= now() - INTERVAL %d SECOND
			GROUP BY ts, dev, MetricName
			HAVING `+TwoSamples+`
		)
		GROUP BY ts
		ORDER BY ts
		LIMIT %d`, intervalSec, sinceSec, maxNodeHistoryPoints)
}

// primaryDiskDeviceQuery 这段时间里挂着的文件系统（挂载点、设备、容量），用来按主磁盘的规则挑一块
var primaryDiskDeviceQuery = `
		SELECT Attributes['mountpoint'] AS mp, Attributes['device'] AS dev, max(Value) AS total
		FROM otel_metrics_gauge
		WHERE MetricName = 'node_filesystem_size_bytes'
		  AND ResourceAttributes['net.host.name'] = ?
		  AND TimeUnix >= now() - INTERVAL %d SECOND
		  AND ` + mountedFilesystemCondition + `
		GROUP BY mp, dev
		LIMIT 200`

// scanHistoryPoints 读 (时间, 值) 两列，值经 conv 换算
func (r *metricsRepository) scanHistoryPoints(ctx context.Context, name, query string, conv func(float64) float64, args ...any) ([]metrics.Point, error) {
	series, err := r.scanHistoryColumns(ctx, name, query, []string{name}, conv, args...)
	return series[name], err
}

// scanHistoryColumns 读一列时间、几列值（与 keys 一一对应），值经 conv 换算：各条曲线的点数与时刻都一样
func (r *metricsRepository) scanHistoryColumns(ctx context.Context, name, query string, keys []string, conv func(float64) float64, args ...any) (nodeSeries, error) {
	skips := newScanSkips(name)
	defer skips.report()
	rows, err := r.client.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	series := nodeSeries{}
	for _, key := range keys {
		series[key] = []metrics.Point{}
	}
	for rows.Next() {
		var at time.Time
		values := make([]float64, len(keys))
		into := []any{&at}
		for i := range values {
			into = append(into, &values[i])
		}
		if err := rows.Scan(into...); err != nil {
			skips.add(err)
			continue
		}
		for i, key := range keys {
			series[key] = append(series[key], metrics.Point{Timestamp: at, Value: conv(values[i])})
		}
	}
	return series, rows.Err()
}

// withTotal 补上两条曲线之和
func withTotal(series nodeSeries, total, a, b string) nodeSeries {
	sum := make([]metrics.Point, len(series[a]))
	for i, p := range series[a] {
		sum[i] = metrics.Point{Timestamp: p.Timestamp, Value: roundTo(p.Value+series[b][i].Value, 2)}
	}
	series[total] = sum
	return series
}

// queryMemPressureHistory 内存压力（百分比，与 fillPSI 的 MemSomePct 同一算法）
func (r *metricsRepository) queryMemPressureHistory(ctx context.Context, ip string, sinceSec int64, intervalSec int) ([]metrics.Point, error) {
	return r.scanHistoryPoints(ctx, "queryMemPressureHistory", memPressureHistoryQuery(intervalSec, sinceSec),
		func(v float64) float64 { return roundTo(clamp(v*100, 0, 100), 2) }, ip)
}

// queryNetworkHistory 网络（字节 / 秒）：收、发与合计
func (r *metricsRepository) queryNetworkHistory(ctx context.Context, ip string, sinceSec int64, intervalSec int) (nodeSeries, error) {
	series, err := r.scanHistoryColumns(ctx, "queryNetworkHistory", networkHistoryQuery(intervalSec, sinceSec), []string{"netRx", "netTx"},
		func(v float64) float64 { return roundTo(v, 2) }, ip)
	if err != nil {
		return nil, err
	}
	return withTotal(series, "network", "netRx", "netTx"), nil
}

// queryDiskIOHistory 主磁盘的读、写与合计（字节 / 秒）：主磁盘按 metrics.NodeMetrics.PrimaryDiskIndex 挑（根分区优先），
// IO 计数在整盘的块设备上；这段时间里没有挂着的文件系统时为空
func (r *metricsRepository) queryDiskIOHistory(ctx context.Context, ip string, sinceSec int64, intervalSec int) (nodeSeries, error) {
	rows, err := r.client.Query(ctx, fmt.Sprintf(primaryDiskDeviceQuery, sinceSec), ip)
	if err != nil {
		return nil, err
	}
	var disks metrics.NodeMetrics
	for rows.Next() {
		var d metrics.NodeDisk
		var total float64
		if err := rows.Scan(&d.MountPoint, &d.Device, &total); err != nil {
			continue
		}
		d.TotalBytes = int64(total)
		disks.Disks = append(disks.Disks, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	primary := disks.GetPrimaryDisk()
	if primary == nil || primary.DeviceMapperVolume() {
		// LVM 等卷：读写计数在 dm-N 上，对不上这块盘（Master 写明原因），不白查
		return nil, nil
	}
	device := normalizeBlockDevice(primary.Device)
	if primary.RootAlias() {
		whole, err := r.wholeDisks(ctx, ip, sinceSec)
		if err != nil {
			return nil, err
		}
		if device = metrics.RootBlockDevice(disks.Disks, whole); device == "" {
			return nil, nil // 认不出是哪块盘（Master 写明原因）
		}
	}
	series, err := r.scanHistoryColumns(ctx, "queryDiskIOHistory", diskIOHistoryQuery(intervalSec, sinceSec), []string{"diskRead", "diskWrite"},
		func(v float64) float64 { return roundTo(v, 2) }, ip, device)
	if err != nil {
		return nil, err
	}
	return withTotal(series, "diskIO", "diskRead", "diskWrite"), nil
}

// wholeDisksQuery 这段时间里读写计数里出现过的设备
const wholeDisksQuery = `
		SELECT DISTINCT Attributes['device'] AS device
		FROM otel_metrics_sum
		WHERE MetricName = 'node_disk_written_bytes_total'
		  AND ResourceAttributes['net.host.name'] = ?
		  AND TimeUnix >= now() - INTERVAL %d SECOND
		LIMIT 200`

func (r *metricsRepository) wholeDisks(ctx context.Context, ip string, sinceSec int64) ([]string, error) {
	rows, err := r.client.Query(ctx, fmt.Sprintf(wholeDisksQuery, sinceSec), ip)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var dev string
		if err := rows.Scan(&dev); err != nil {
			return nil, err
		}
		if isWholeBlockDevice(dev) {
			out = append(out, dev)
		}
	}
	return out, rows.Err()
}

// GetNodeDiskFullestHistory 告警条件「磁盘」回放：每格最满的已挂载分区的用量（百分比）。
// 节点详情的磁盘曲线（get_history 的 disk）是根分区，含义不同，不共用
func (r *metricsRepository) GetNodeDiskFullestHistory(ctx context.Context, nodeName string, since time.Duration) ([]metrics.Point, error) {
	hostID := r.resolveHostID(ctx, nodeName)
	return r.scanHistoryPoints(ctx, "queryDiskFullestHistory", diskFullestHistoryQuery(historyIntervalSec(since), sinceSeconds(since)),
		func(v float64) float64 { return roundTo(clamp(v, 0, 100), 2) }, hostID)
}
