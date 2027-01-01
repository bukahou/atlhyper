package check

import (
	"context"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/atlhyper_station/sdk"
	"AtlHyper/common/logger"
	"AtlHyper/common/metricnames"
)

// probeContractWindow 探测每 30 秒一轮：15 分钟里一条都没有就是没进来
const probeContractWindow = 15 * time.Minute

// RunProbeContractChecks 外部探测的结果有没有进 ClickHouse：立即查一次，之后每 interval 重查。
// 只在配了 OTLP 出口时调用；采集器的指标管道没接上 OTLP、或名字被改写时，SLO 页「从外面看」会静默空白
func RunProbeContractChecks(ctx context.Context, client sdk.ClickHouseClient, interval time.Duration) {
	if client == nil {
		return
	}
	// 第一轮探测要等目标读到、发出一次，先等一个窗口的零头
	select {
	case <-ctx.Done():
		return
	case <-time.After(2 * time.Minute):
	}
	VerifyProbeMetricsCollected(ctx, client)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			VerifyProbeMetricsCollected(ctx, client)
		}
	}
}

// VerifyProbeMetricsCollected 核对 ProbeMetrics 清单里的每个指标近期在 ClickHouse 是否有数据
func VerifyProbeMetricsCollected(ctx context.Context, client sdk.ClickHouseClient) {
	q := fmt.Sprintf(`SELECT DISTINCT MetricName FROM otel_metrics_gauge
		WHERE ServiceName = ? AND TimeUnix >= now() - INTERVAL %d SECOND LIMIT 100`, sqlpart.SinceSeconds(probeContractWindow))
	rows, err := client.Query(ctx, q, metricnames.ProbeServiceName)
	if err != nil {
		logger.Warn("[契约自检] 探测指标核对查询失败", "err", err)
		return
	}
	defer rows.Close()
	seen := map[string]bool{}
	for rows.Next() {
		var n string
		if rows.Scan(&n) == nil {
			seen[n] = true
		}
	}
	if err := rows.Err(); err != nil {
		logger.Warn("[契约自检] 探测指标核对读取失败", "err", err)
		return
	}
	var missing []string
	for _, m := range metricnames.ProbeMetrics {
		if !seen[m] {
			missing = append(missing, m)
		}
	}
	if len(missing) > 0 {
		logger.Error("[契约漂移] 外部探测的指标没有进 ClickHouse，SLO 页「从外面看」将空白",
			"缺失", strings.Join(missing, ","),
			"处理", "核对 OTEL_EXPORTER_OTLP_ENDPOINT 与采集器的 OTLP 接收、metrics 管道")
		return
	}
	logger.Info("[契约自检] 通过", "table", "otel_metrics_gauge", "service", metricnames.ProbeServiceName, "指标", len(metricnames.ProbeMetrics))
}
