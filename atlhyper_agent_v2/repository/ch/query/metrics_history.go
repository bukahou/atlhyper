package query

import (
	"context"
	"fmt"

	"AtlHyper/model_v3/metrics"
)

// 节点历史里与 1 小时内预聚合同一口径的三项：内存压力（PSI 内存 some）、主磁盘读 + 写、在用网卡收 + 发（不算 lo）。
// 每项一条按时间桶聚合的查询，带主机、时间窗与行数上限。

// maxNodeHistoryPoints 一项历史最多读多少个时间桶（7 天按 15 分钟一桶是 672 个）
const maxNodeHistoryPoints = 5000

// memPressureHistoryQuery 每桶「有进程在等内存」的时间占比（PSI memory some 的秒数计数器的速率）
func memPressureHistoryQuery(intervalSec int, sinceSec int64) string {
	return fmt.Sprintf(`
		SELECT toStartOfInterval(TimeUnix, INTERVAL %d SECOND) AS ts, `+CounterRateExpr+` AS rate
		FROM otel_metrics_sum
		WHERE MetricName = 'node_pressure_memory_waiting_seconds_total'
		  AND ResourceAttributes['net.host.name'] = ?
		  AND TimeUnix >= now() - INTERVAL %d SECOND
		GROUP BY ts
		HAVING count() >= 2
		ORDER BY ts
		LIMIT %d`, intervalSec, sinceSec, maxNodeHistoryPoints)
}

// diskIOHistoryQuery 每桶一块盘的读 + 写字节速率（device 是整盘的块设备名）
func diskIOHistoryQuery(intervalSec int, sinceSec int64) string {
	return fmt.Sprintf(`
		SELECT ts, sum(rate) AS bps
		FROM (
			SELECT toStartOfInterval(TimeUnix, INTERVAL %d SECOND) AS ts, MetricName, `+CounterRateExpr+` AS rate
			FROM otel_metrics_sum
			WHERE MetricName IN ('node_disk_read_bytes_total', 'node_disk_written_bytes_total')
			  AND ResourceAttributes['net.host.name'] = ?
			  AND Attributes['device'] = ?
			  AND TimeUnix >= now() - INTERVAL %d SECOND
			GROUP BY ts, MetricName
			HAVING count() >= 2
		)
		GROUP BY ts
		ORDER BY ts
		LIMIT %d`, intervalSec, sinceSec, maxNodeHistoryPoints)
}

// networkHistoryQuery 每桶各网卡（不算 lo）收 + 发字节速率之和；没在用的网卡没有流量，不另判
func networkHistoryQuery(intervalSec int, sinceSec int64) string {
	return fmt.Sprintf(`
		SELECT ts, sum(rate) AS bps
		FROM (
			SELECT toStartOfInterval(TimeUnix, INTERVAL %d SECOND) AS ts, Attributes['device'] AS dev, MetricName, `+CounterRateExpr+` AS rate
			FROM otel_metrics_sum
			WHERE MetricName IN ('node_network_receive_bytes_total', 'node_network_transmit_bytes_total')
			  AND ResourceAttributes['net.host.name'] = ?
			  AND Attributes['device'] != 'lo'
			  AND TimeUnix >= now() - INTERVAL %d SECOND
			GROUP BY ts, dev, MetricName
			HAVING count() >= 2
		)
		GROUP BY ts
		ORDER BY ts
		LIMIT %d`, intervalSec, sinceSec, maxNodeHistoryPoints)
}

// primaryDiskDeviceQuery 这段时间里挂着的文件系统（挂载点、设备、容量），用来按主磁盘的规则挑一块
const primaryDiskDeviceQuery = `
		SELECT Attributes['mountpoint'] AS mp, Attributes['device'] AS dev, max(Value) AS total
		FROM otel_metrics_gauge
		WHERE MetricName = 'node_filesystem_size_bytes'
		  AND ResourceAttributes['net.host.name'] = ?
		  AND TimeUnix >= now() - INTERVAL %d SECOND
		  AND Attributes['fstype'] NOT IN ('tmpfs', 'devtmpfs', 'overlay', 'squashfs')
		GROUP BY mp, dev
		LIMIT 200`

// scanHistoryPoints 读 (时间, 值) 两列，值经 conv 换算
func (r *metricsRepository) scanHistoryPoints(ctx context.Context, name, query string, conv func(float64) float64, args ...any) ([]metrics.Point, error) {
	skips := newScanSkips(name)
	defer skips.report()
	rows, err := r.client.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	points := []metrics.Point{}
	for rows.Next() {
		var p metrics.Point
		if err := rows.Scan(&p.Timestamp, &p.Value); err != nil {
			skips.add(err)
			continue
		}
		p.Value = conv(p.Value)
		points = append(points, p)
	}
	return points, rows.Err()
}

// queryMemPressureHistory 内存压力（百分比，与 fillPSI 的 MemSomePct 同一算法）
func (r *metricsRepository) queryMemPressureHistory(ctx context.Context, ip string, sinceSec int64, intervalSec int) ([]metrics.Point, error) {
	return r.scanHistoryPoints(ctx, "queryMemPressureHistory", memPressureHistoryQuery(intervalSec, sinceSec),
		func(v float64) float64 { return roundTo(clamp(v*100, 0, 100), 2) }, ip)
}

// queryNetworkHistory 网络（字节 / 秒，收 + 发）
func (r *metricsRepository) queryNetworkHistory(ctx context.Context, ip string, sinceSec int64, intervalSec int) ([]metrics.Point, error) {
	return r.scanHistoryPoints(ctx, "queryNetworkHistory", networkHistoryQuery(intervalSec, sinceSec),
		func(v float64) float64 { return roundTo(v, 2) }, ip)
}

// queryDiskIOHistory 主磁盘读 + 写（字节 / 秒）：主磁盘按 metrics.NodeMetrics.PrimaryDiskIndex 挑（根分区优先），
// IO 计数在整盘的块设备上；这段时间里没有挂着的文件系统时为空
func (r *metricsRepository) queryDiskIOHistory(ctx context.Context, ip string, sinceSec int64, intervalSec int) ([]metrics.Point, error) {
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
		return []metrics.Point{}, nil
	}
	return r.scanHistoryPoints(ctx, "queryDiskIOHistory", diskIOHistoryQuery(intervalSec, sinceSec),
		func(v float64) float64 { return roundTo(v, 2) }, ip, normalizeBlockDevice(primary.Device))
}
