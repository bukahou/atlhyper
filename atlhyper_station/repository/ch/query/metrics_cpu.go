// metrics_cpu.go 节点的 CPU：使用率、各核、负载、频率。

package query

import (
	"context"

	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/model/metrics"
)

// fillCPU 填充 CPU 指标；rated = 用量算得出来（要两次采样）
func (r *metricsRepository) fillCPU(ctx context.Context, ip string, nm *metrics.NodeMetrics) (rated bool, err error) {
	skips := sqlpart.NewScanSkips("fillCPU")
	defer skips.Report()
	// CPU usage from rate of node_cpu_seconds_total
	query := `
		SELECT Attributes['mode'] AS mode, ` + sqlpart.CounterRateExpr + ` AS rate
		FROM otel_metrics_sum
		WHERE MetricName = 'node_cpu_seconds_total'
		  AND ResourceAttributes['net.host.name'] = ?
		  AND TimeUnix >= now() - INTERVAL 5 MINUTE
		GROUP BY Attributes['cpu'], mode
		HAVING ` + sqlpart.TwoSamples + `
	`
	rows, err := r.client.Query(ctx, query, ip)
	if err != nil {
		return rated, err
	}
	defer rows.Close()

	modeRates := make(map[string]float64)
	var totalRate float64
	var coreCount int
	seen := make(map[string]bool)

	for rows.Next() {
		var mode string
		var rate float64
		if err := rows.Scan(&mode, &rate); err != nil {
			skips.Add(err)
			continue
		}
		modeRates[mode] += rate
		totalRate += rate
		if !seen[mode] {
			seen[mode] = true
		}
	}

	// Count unique cores from idle mode
	coreQuery := `
		SELECT count(DISTINCT Attributes['cpu'])
		FROM otel_metrics_sum
		WHERE MetricName = 'node_cpu_seconds_total'
		  AND ResourceAttributes['net.host.name'] = ?
		  AND TimeUnix >= now() - INTERVAL 5 MINUTE
	`
	r.client.QueryRow(ctx, coreQuery, ip).Scan(&coreCount)

	if rated = totalRate > 0; rated {
		nm.CPU.UsagePct = sqlpart.RoundTo(sqlpart.Clamp((1-modeRates["idle"]/totalRate)*100, 0, 100), 2)
		nm.CPU.UserPct = sqlpart.RoundTo(safeDivPct(modeRates["user"], totalRate), 2)
		nm.CPU.SystemPct = sqlpart.RoundTo(safeDivPct(modeRates["system"], totalRate), 2)
		nm.CPU.IOWaitPct = sqlpart.RoundTo(safeDivPct(modeRates["iowait"], totalRate), 2)
	}
	nm.CPU.Cores = coreCount

	// Load averages (gauge)
	loadQuery := `
		SELECT MetricName, argMax(Value, TimeUnix)
		FROM otel_metrics_gauge
		WHERE MetricName IN ('node_load1', 'node_load5', 'node_load15')
		  AND ResourceAttributes['net.host.name'] = ?
		  AND TimeUnix >= now() - INTERVAL 2 MINUTE
		GROUP BY MetricName
	`
	loadRows, err := r.client.Query(ctx, loadQuery, ip)
	if err != nil {
		return rated, err
	}
	defer loadRows.Close()

	for loadRows.Next() {
		var name string
		var val float64
		if err := loadRows.Scan(&name, &val); err != nil {
			continue
		}
		switch name {
		case "node_load1":
			nm.CPU.Load1 = sqlpart.RoundTo(val, 2)
		case "node_load5":
			nm.CPU.Load5 = sqlpart.RoundTo(val, 2)
		case "node_load15":
			nm.CPU.Load15 = sqlpart.RoundTo(val, 2)
		}
	}

	// 各核当前频率 + 标称最高频率（cpufreq collector；热降频判定在 Master）
	//
	// 窗口取 5 分钟而非 2 分钟：实测偶发某个节点这一格变成「无数据」，
	// 每次还换一台 —— ClickHouse 瞬时抖动而已，数据本身一直在。
	// argMax 取的仍是最新值，放宽窗口不影响准确性。
	freqRows, err := r.client.Query(ctx, `
		SELECT toUInt32OrZero(Attributes['cpu']) AS cpu,
		       argMaxIf(Value, TimeUnix, MetricName='node_cpu_scaling_frequency_hertz') AS cur,
		       argMaxIf(Value, TimeUnix, MetricName='node_cpu_scaling_frequency_max_hertz') AS maxv
		FROM otel_metrics_gauge
		WHERE MetricName IN ('node_cpu_scaling_frequency_hertz', 'node_cpu_scaling_frequency_max_hertz')
		  AND ResourceAttributes['net.host.name'] = ?
		  AND TimeUnix >= now() - INTERVAL 5 MINUTE
		GROUP BY cpu
		ORDER BY cpu
	`, ip)
	if err != nil {
		return rated, err
	}
	defer freqRows.Close()
	for freqRows.Next() {
		var cpu uint32
		var cur, maxv float64
		if err := freqRows.Scan(&cpu, &cur, &maxv); err != nil {
			continue
		}
		nm.CPU.FreqHz = append(nm.CPU.FreqHz, cur)
		if maxv > nm.CPU.FreqMaxHz {
			nm.CPU.FreqMaxHz = maxv
		}
	}
	return rated, nil
}

// safeDivPct 安全百分比计算
func safeDivPct(a, b float64) float64 {
	if b == 0 {
		return 0
	}
	return (a / b) * 100
}
