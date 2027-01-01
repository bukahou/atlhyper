// metrics_system.go 节点的操作系统一层：压力（PSI）、缺页与换页、软中断、内核版本与架构。

package query

import (
	"context"
	"fmt"

	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/model/metrics"
)

// fillPSI 填充 Pressure Stall Info；rated = 算得出来（要两次采样；内核没开 PSI 的机器一直没有）
func (r *metricsRepository) fillPSI(ctx context.Context, ip string, nm *metrics.NodeMetrics) (rated bool, err error) {
	skips := sqlpart.NewScanSkips("fillPSI")
	defer skips.Report()
	query := `
		SELECT MetricName, ` + sqlpart.CounterRateExpr + ` AS rate
		FROM otel_metrics_sum
		WHERE MetricName IN (
			'node_pressure_cpu_waiting_seconds_total',
			'node_pressure_memory_waiting_seconds_total',
			'node_pressure_memory_stalled_seconds_total',
			'node_pressure_io_waiting_seconds_total',
			'node_pressure_io_stalled_seconds_total'
		)
		AND ResourceAttributes['net.host.name'] = ?
		AND TimeUnix >= now() - INTERVAL 5 MINUTE
		GROUP BY MetricName
		HAVING ` + sqlpart.TwoSamples + `
	`
	rows, err := r.client.Query(ctx, query, ip)
	if err != nil {
		return rated, err
	}
	defer rows.Close()

	for rows.Next() {
		var name string
		var rate float64
		if err := rows.Scan(&name, &rate); err != nil {
			skips.Add(err)
			continue
		}
		rated = true
		pct := sqlpart.RoundTo(sqlpart.Clamp(rate*100, 0, 100), 2)
		switch name {
		case "node_pressure_cpu_waiting_seconds_total":
			nm.PSI.CPUSomePct = pct
		case "node_pressure_memory_waiting_seconds_total":
			nm.PSI.MemSomePct = pct
		case "node_pressure_memory_stalled_seconds_total":
			nm.PSI.MemFullPct = pct
		case "node_pressure_io_waiting_seconds_total":
			nm.PSI.IOSomePct = pct
		case "node_pressure_io_stalled_seconds_total":
			nm.PSI.IOFullPct = pct
		}
	}
	return rated, nil
}

// fillVMStat 填充 VMStat + Softnet；rated = 算得出来（要两次采样）
// vmstat 指标在 gauge 表（OTel collector 将其归类为 gauge），softnet 在 sum 表
func (r *metricsRepository) fillVMStat(ctx context.Context, ip string, nm *metrics.NodeMetrics) (rated bool, err error) {
	skips := sqlpart.NewScanSkips("fillVMStat")
	defer skips.Report()
	rateQuery := `
		SELECT MetricName, ` + sqlpart.CounterRateExpr + ` AS rate
		FROM %s
		WHERE MetricName IN (%s)
		AND ResourceAttributes['net.host.name'] = ?
		AND TimeUnix >= now() - INTERVAL 5 MINUTE
		GROUP BY MetricName
		HAVING ` + sqlpart.TwoSamples + `
	`

	// vmstat: gauge 表
	vmstatQuery := fmt.Sprintf(rateQuery, "otel_metrics_gauge",
		"'node_vmstat_pgfault', 'node_vmstat_pgmajfault', 'node_vmstat_pswpin', 'node_vmstat_pswpout'")
	// softnet: sum 表
	softnetQuery := fmt.Sprintf(rateQuery, "otel_metrics_sum",
		"'node_softnet_dropped_total', 'node_softnet_times_squeezed_total'")

	var firstErr error
	for _, q := range []string{vmstatQuery, softnetQuery} {
		rows, err := r.client.Query(ctx, q, ip)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		for rows.Next() {
			var name string
			var rate float64
			if err := rows.Scan(&name, &rate); err != nil {
				skips.Add(err)
				continue
			}
			rated = true
			switch name {
			case "node_vmstat_pgfault":
				nm.VMStat.PgFaultPerSec = sqlpart.RoundTo(rate, 2)
			case "node_vmstat_pgmajfault":
				nm.VMStat.PgMajFaultPerSec = sqlpart.RoundTo(rate, 2)
			case "node_vmstat_pswpin":
				nm.VMStat.PswpInPerSec = sqlpart.RoundTo(rate, 2)
			case "node_vmstat_pswpout":
				nm.VMStat.PswpOutPerSec = sqlpart.RoundTo(rate, 2)
			case "node_softnet_dropped_total":
				nm.Softnet.DroppedPerSec = sqlpart.RoundTo(rate, 2)
			case "node_softnet_times_squeezed_total":
				nm.Softnet.SqueezedPerSec = sqlpart.RoundTo(rate, 2)
			}
		}
		rows.Close()
	}

	return rated, firstErr
}

// unameQuery 取某节点最近一条 uname 标签。
//
// ⚠️ 必须带时间窗：ORDER BY TimeUnix DESC LIMIT 1 用不上主键（TimeUnix 排在 Map 列之后），
// 没有时间条件就扫全部 7 天分区 —— 2026-09-11 实测单次 128,789 行 / 45 MiB，
// 每 30s × 每节点 × 每 agent，是全库扫描量第一名；加 15 分钟窗后 7,349 行 / 1.19 MiB。
// uname 每 15s 上报一次，15 分钟内必有值；超过 15 分钟没上报时其他指标早已 Unavailable。
const unameQuery = `
		SELECT Attributes['release'], Attributes['machine']
		FROM otel_metrics_gauge
		WHERE MetricName = 'node_uname_info'
		  AND ResourceAttributes['net.host.name'] = ?
		  AND TimeUnix >= now() - INTERVAL 15 MINUTE
		ORDER BY TimeUnix DESC LIMIT 1
	`

// fillSystemInfo 填充 Kernel，并返回 uname machine（x86_64 / aarch64，画像识别用）。
// Uptime 由 fillScalarGauges 从 node_boot_time_seconds 换算。
func (r *metricsRepository) fillSystemInfo(ctx context.Context, ip string, nm *metrics.NodeMetrics) (string, error) {
	// Kernel + machine from uname info labels。
	// 开机时间已并入 fillScalarGauges，这里只剩 uname。
	var kernel, machine string
	err := r.client.QueryRow(ctx, unameQuery, ip).Scan(&kernel, &machine)
	if err == nil {
		nm.Kernel = kernel
	}

	return machine, nil
}
