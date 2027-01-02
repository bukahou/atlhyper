// metrics_gauges.go 一次查回的那批标量 gauge，与它们各写进哪个字段。

package node

import (
	"context"
	"time"

	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/model/metrics"
)

// fillScalarGauges 一次查回该节点全部「标量 gauge」指标。
//
// 内存 / TCP / 系统资源 / OOM / 欠压 / 开机时间原本是 6 个独立查询，
// 但它们形状完全一样（gauge 表 + argMax + GROUP BY MetricName），
// 唯一差别只是 IN 列表 —— 合成一个查询后每个节点少 5 次往返。
//
// 为什么值得合：实测每节点 27 个查询、7 个节点串行共享一个 30 秒 ctx，
// ClickHouse 单实例平均 440ms/查询，后半段节点的查询会被 context 取消。
// 减少往返次数比调大超时更治本。
// 详见 config 仓 global/incidents/2026-08-24-atlhyper-metrics-blank-page.md
//
// 一并取 count()：欠压位需要用它区分「没有这个传感器」和「传感器读数为 0」。
func (r *metricsRepository) fillScalarGauges(ctx context.Context, ip string, nm *metrics.NodeMetrics) error {
	skips := sqlpart.NewScanSkips("fillScalarGauges")
	defer skips.Report()
	query := `
		SELECT MetricName, argMax(Value, TimeUnix) AS v, count() AS n
		FROM otel_metrics_gauge
		WHERE MetricName IN (
			'node_memory_MemTotal_bytes', 'node_memory_MemAvailable_bytes',
			'node_memory_MemFree_bytes', 'node_memory_Cached_bytes',
			'node_memory_Buffers_bytes', 'node_memory_SwapTotal_bytes',
			'node_memory_SwapFree_bytes',
			'node_netstat_Tcp_CurrEstab', 'node_sockstat_TCP_alloc',
			'node_sockstat_TCP_inuse', 'node_sockstat_TCP_tw', 'node_sockstat_sockets_used',
			'node_nf_conntrack_entries', 'node_nf_conntrack_entries_limit',
			'node_filefd_allocated', 'node_filefd_maximum', 'node_entropy_available_bits',
			'node_procs_running', 'node_procs_blocked', 'node_arp_entries',
			'node_timex_offset_seconds', 'node_timex_sync_status',
			'node_vmstat_oom_kill', 'node_boot_time_seconds',
			'node_hwmon_in_lcrit_alarm_volts', '` + metrics.MetricAgentMemory + `'
		)
		AND ResourceAttributes['net.host.name'] = ?
		AND TimeUnix >= now() - INTERVAL 2 MINUTE
		GROUP BY MetricName
	`
	rows, err := r.client.Query(ctx, query, ip)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var name string
		var val float64
		var cnt uint64
		if err := rows.Scan(&name, &val, &cnt); err != nil {
			skips.Add(err)
			continue
		}
		applyScalarGauge(nm, name, val, cnt)
	}

	if nm.Memory.TotalBytes > 0 {
		nm.Memory.UsagePct = sqlpart.RoundTo(sqlpart.Clamp(
			(1-float64(nm.Memory.AvailableBytes)/float64(nm.Memory.TotalBytes))*100, 0, 100), 2)
	}
	if nm.Memory.SwapTotalBytes > 0 {
		nm.Memory.SwapUsagePct = sqlpart.RoundTo(sqlpart.Clamp(
			(1-float64(nm.Memory.SwapFreeBytes)/float64(nm.Memory.SwapTotalBytes))*100, 0, 100), 2)
	}
	nm.Memory.OOMKillsRecent = r.recentOOMKills(ctx, ip)
	return nil
}

// applyScalarGauge 把一个标量指标写进对应字段。
// 抽出来是为了能单测这张映射表 —— 合并查询最大的风险就是映射写错。
func applyScalarGauge(nm *metrics.NodeMetrics, name string, val float64, cnt uint64) {
	switch name {
	// ── 内存 ──
	case "node_memory_MemTotal_bytes":
		nm.Memory.TotalBytes = int64(val)
	case "node_memory_MemAvailable_bytes":
		nm.Memory.AvailableBytes = int64(val)
	case "node_memory_MemFree_bytes":
		nm.Memory.FreeBytes = int64(val)
	case "node_memory_Cached_bytes":
		nm.Memory.CachedBytes = int64(val)
	case "node_memory_Buffers_bytes":
		nm.Memory.BuffersBytes = int64(val)
	case "node_memory_SwapTotal_bytes":
		nm.Memory.SwapTotalBytes = int64(val)
	case "node_memory_SwapFree_bytes":
		nm.Memory.SwapFreeBytes = int64(val)

	// ── TCP / socket ──
	case "node_netstat_Tcp_CurrEstab":
		nm.TCP.CurrEstab = int64(val)
	case "node_sockstat_TCP_alloc":
		nm.TCP.Alloc = int64(val)
	case "node_sockstat_TCP_inuse":
		nm.TCP.InUse = int64(val)
	case "node_sockstat_TCP_tw":
		nm.TCP.TimeWait = int64(val)
	case "node_sockstat_sockets_used":
		nm.TCP.SocketsUsed = int64(val)

	// ── 系统资源 ──
	case "node_nf_conntrack_entries":
		nm.System.ConntrackEntries = int64(val)
	case "node_nf_conntrack_entries_limit":
		nm.System.ConntrackLimit = int64(val)
	case "node_filefd_allocated":
		nm.System.FilefdAllocated = int64(val)
	case "node_filefd_maximum":
		// 现代内核 fs.file-max 默认 2^63-1 = 无限制；
		// 透传会让前端渲染出「Max: 9223372036854.8M」这种天文数字
		if val >= 1e15 {
			nm.System.FilefdUnlimited = true
		} else {
			nm.System.FilefdMax = int64(val)
		}
	case "node_entropy_available_bits":
		nm.System.EntropyBits = int64(val)
	case "node_procs_running":
		nm.System.ProcsRunning = int64(val)
	case "node_procs_blocked":
		nm.System.ProcsBlocked = int64(val)
	case "node_arp_entries":
		// 按网卡上报，多网卡时 argMax 只留一条；家庭集群每台只有一块业务网卡
		nm.System.ArpEntries = int64(val)
	case "node_timex_offset_seconds":
		nm.System.TimeOffsetMs = sqlpart.RoundTo(val*1000, 3)
	case "node_timex_sync_status":
		nm.System.TimeSynced, nm.System.TimeSyncKnown = val > 0, true

	// ── 内存错误：用累计值而非速率，一次 OOM 后速率立刻归零，
	//    但「这台机器杀过进程」必须一直看得见 ──
	case "node_vmstat_oom_kill":
		nm.Memory.OOMKillTotal = int64(val)

	// ── 开机时间 ──
	case "node_boot_time_seconds":
		if val > 0 {
			nm.Uptime = time.Now().Unix() - int64(val)
		}

	// ── 外面的机器上的 Agent 自己 ──
	case metrics.MetricAgentMemory:
		nm.AgentMemoryBytes = int64(val)

	// ── 欠压（只有树莓派有这个传感器）──
	case "node_hwmon_in_lcrit_alarm_volts":
		if cnt > 0 {
			alarm := val > 0
			if nm.Hardware == nil {
				nm.Hardware = &metrics.NodeHardware{
					Fans:    []metrics.FanSensor{},
					Cooling: []metrics.CoolingDevice{},
				}
			}
			nm.Hardware.UndervoltAlarm = &alarm
		}
	}
}
