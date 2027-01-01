// metrics_disk.go 节点的磁盘：各分区的容量、整盘的读写，与两边设备名的对应。

package query

import (
	"context"
	"maps"
	"slices"

	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/model/metrics"
)

// nodeDisksNowQuery 各已挂载分区最近一次的容量、剩余、inode、只读（容量 gauge）
var nodeDisksNowQuery = `
		SELECT Attributes['device'] AS device,
		       Attributes['mountpoint'] AS mp,
		       Attributes['fstype'] AS fs,
		       argMaxIf(Value, TimeUnix, MetricName='node_filesystem_size_bytes') AS total,
		       argMaxIf(Value, TimeUnix, MetricName='node_filesystem_avail_bytes') AS avail,
		       argMaxIf(Value, TimeUnix, MetricName='node_filesystem_files') AS inodes,
		       argMaxIf(Value, TimeUnix, MetricName='node_filesystem_files_free') AS inodesFree,
		       argMaxIf(Value, TimeUnix, MetricName='node_filesystem_readonly') AS readonly
		FROM otel_metrics_gauge
		WHERE MetricName IN (
			'node_filesystem_size_bytes', 'node_filesystem_avail_bytes',
			'node_filesystem_files', 'node_filesystem_files_free', 'node_filesystem_readonly'
		)
		  AND ResourceAttributes['net.host.name'] = ?
		  AND TimeUnix >= now() - INTERVAL 2 MINUTE
		  AND ` + mountedFilesystemCondition + `
		GROUP BY device, mp, fs
		HAVING total > 0
	`

// fillDisks 填充磁盘指标；rated = 读写算得出来（要两次采样）
func (r *metricsRepository) fillDisks(ctx context.Context, ip string, nm *metrics.NodeMetrics) (rated bool, err error) {
	skips := sqlpart.NewScanSkips("fillDisks")
	defer skips.Report()
	rows, err := r.client.Query(ctx, nodeDisksNowQuery, ip)
	if err != nil {
		return rated, err
	}
	defer rows.Close()

	// 一块物理盘可能挂多个分区，容量按行保留（用户看的是挂载点），
	// IO 是设备级的，按归一化后的块设备名索引，稍后回填到它的每个分区行
	var fsDisks []*metrics.NodeDisk
	byBlockDev := make(map[string][]*metrics.NodeDisk)
	for rows.Next() {
		var d metrics.NodeDisk
		var total, avail, inodes, inodesFree, readonly float64
		if err := rows.Scan(&d.Device, &d.MountPoint, &d.FSType, &total, &avail, &inodes, &inodesFree, &readonly); err != nil {
			skips.Add(err)
			continue
		}
		d.TotalBytes = int64(total)
		d.AvailBytes = int64(avail)
		if total > 0 {
			d.UsagePct = sqlpart.RoundTo(sqlpart.Clamp((1-avail/total)*100, 0, 100), 2)
		}
		if inodes > 0 {
			d.InodeUsagePct = sqlpart.RoundTo(sqlpart.Clamp((1-inodesFree/inodes)*100, 0, 100), 2)
		}
		d.ReadOnly = readonly > 0
		fsDisks = append(fsDisks, &d)
		blk := normalizeBlockDevice(d.Device)
		byBlockDev[blk] = append(byBlockDev[blk], &d)
	}

	// IO rates (sum)
	ioQuery := `
		SELECT Attributes['device'] AS device, MetricName, ` + sqlpart.CounterRateExpr + ` AS rate
		FROM otel_metrics_sum
		WHERE MetricName IN (
			'node_disk_read_bytes_total', 'node_disk_written_bytes_total',
			'node_disk_reads_completed_total', 'node_disk_writes_completed_total',
			'node_disk_io_time_seconds_total',
			'node_disk_read_time_seconds_total', 'node_disk_write_time_seconds_total',
			'node_disk_io_time_weighted_seconds_total'
		)
		AND ResourceAttributes['net.host.name'] = ?
		AND TimeUnix >= now() - INTERVAL 5 MINUTE
		GROUP BY device, MetricName
		HAVING ` + sqlpart.TwoSamples + `
	`
	ioRows, err := r.client.Query(ctx, ioQuery, ip)
	if err != nil {
		return rated, err
	}
	defer ioRows.Close()

	// 块设备级 IO 先攒在这里，最后回填到对应的分区行
	type blockIO struct {
		readBytes, writeBytes, readIOPS, writeIOPS, utilPct, queue float64
		readTime, writeTime                                        float64
	}
	blockIOs := make(map[string]*blockIO)

	for ioRows.Next() {
		var device, metricName string
		var rate float64
		if err := ioRows.Scan(&device, &metricName, &rate); err != nil {
			continue
		}
		rated = true
		if !isWholeBlockDevice(device) {
			continue // 分区级记录已包含在整盘行里
		}
		b, ok := blockIOs[device]
		if !ok {
			b = &blockIO{}
			blockIOs[device] = b
		}
		switch metricName {
		case "node_disk_read_bytes_total":
			b.readBytes = rate
		case "node_disk_written_bytes_total":
			b.writeBytes = rate
		case "node_disk_reads_completed_total":
			b.readIOPS = rate
		case "node_disk_writes_completed_total":
			b.writeIOPS = rate
		case "node_disk_io_time_seconds_total":
			b.utilPct = sqlpart.Clamp(rate*100, 0, 100)
		case "node_disk_read_time_seconds_total":
			b.readTime = rate
		case "node_disk_write_time_seconds_total":
			b.writeTime = rate
		case "node_disk_io_time_weighted_seconds_total":
			b.queue = rate
		}
	}

	placeRootAlias(byBlockDev, slices.Collect(maps.Keys(blockIOs)))
	flushes := r.diskFlushOf(ctx, ip)
	// 回填：同一块盘的所有分区行共享该盘的 IO 读数
	for dev, b := range blockIOs {
		targets := byBlockDev[dev]
		if len(targets) == 0 {
			// 没有任何文件系统挂在它上面（LVM 的 dm-N、未挂载的盘）——
			// 单独成行，让 IO 至少可见，而不是悄悄丢掉
			d := &metrics.NodeDisk{Device: dev}
			fsDisks = append(fsDisks, d)
			targets = []*metrics.NodeDisk{d}
		}
		for _, d := range targets {
			d.ReadBytesPerSec = sqlpart.RoundTo(b.readBytes, 2)
			d.WriteBytesPerSec = sqlpart.RoundTo(b.writeBytes, 2)
			d.ReadIOPS = sqlpart.RoundTo(b.readIOPS, 2)
			d.WriteIOPS = sqlpart.RoundTo(b.writeIOPS, 2)
			d.IOUtilPct = sqlpart.RoundTo(b.utilPct, 2)
			d.QueueDepth = sqlpart.RoundTo(b.queue, 2)
			d.AwaitReadMs = awaitMs(b.readTime, b.readIOPS)
			d.AwaitWriteMs = awaitMs(b.writeTime, b.writeIOPS)
			if f, ok := flushes[dev]; ok {
				d.Flush = &f
			}
		}
	}

	for _, d := range fsDisks {
		nm.Disks = append(nm.Disks, *d)
	}
	return rated, nil
}

// placeRootAlias 只写着 /dev/root 的几行归到真的那块盘上；认不出是哪块的标成取不到
func placeRootAlias(byBlockDev map[string][]*metrics.NodeDisk, whole []string) {
	rows := byBlockDev["root"]
	if len(rows) == 0 || len(whole) == 0 {
		return
	}
	var mounted []metrics.NodeDisk
	for _, list := range byBlockDev {
		for _, d := range list {
			mounted = append(mounted, *d)
		}
	}
	if dev := metrics.RootBlockDevice(mounted, whole); dev != "" {
		delete(byBlockDev, "root")
		byBlockDev[dev] = append(byBlockDev[dev], rows...)
		return
	}
	for _, d := range rows {
		d.IOUnknown = true
	}
}

// normalizeBlockDevice 把文件系统的设备名归一到 diskstats 用的块设备名。
//
// 两边命名不一致（filesystem: /dev/nvme0n1p2，diskstats: nvme0n1），
// 不归一化就会让同一块盘裂成「有容量无 IO」和「有 IO 无容量」两行。
//
// LVM 例外：/dev/mapper/xxx 在 diskstats 里叫 dm-N，无法从名字推导，保持原样
// —— 那种情况下根分区拿不到 IO，但至少不会张冠李戴。
func normalizeBlockDevice(dev string) string { return metrics.BlockDevice(dev) }

// isWholeBlockDevice 判断是否整盘（而非分区）。
// /proc/diskstats 会同时给出 mmcblk0 与 mmcblk0p1/p2 三行，
// 分区行的读写已经计入整盘行，两者都取会让同一块盘的 IO 重复出现。
func isWholeBlockDevice(dev string) bool {
	return normalizeBlockDevice(dev) == dev
}

// awaitMs 平均 IO 延迟（毫秒）= 累计耗时速率 ÷ 完成次数速率
func awaitMs(timeRate, opsRate float64) float64 {
	if opsRate <= 0 {
		return 0
	}
	return sqlpart.RoundTo(timeRate/opsRate*1000, 2)
}
