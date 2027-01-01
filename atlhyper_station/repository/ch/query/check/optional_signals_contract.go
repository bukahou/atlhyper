package check

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/atlhyper_station/sdk"
	"AtlHyper/common/logger"
	"AtlHyper/model/apm"
)

// optionalSignalsWindow 运行时指标与大模型调用的自检看多久（服务 15 秒报一次运行时指标；大模型调用按需）
const optionalSignalsWindow = "1 HOUR"

// VerifyOptionalSignals 运行时指标（S2）与大模型调用（S5）的自检。
//
// 这两类只有接入了的服务才有，「没有」不算采集断了，所以只记在哪些统一名、几个服务上收到了，
// 不报错；查询失败才告警（查不了就说不出有没有）。
func VerifyOptionalSignals(ctx context.Context, client sdk.ClickHouseClient) {
	if client == nil {
		return
	}
	unifiedOf := map[string]string{}
	var names []any
	for _, s := range append(append([]apm.RuntimeSource{}, apm.RuntimeSumSources...), apm.RuntimeHistogramSources...) {
		if _, ok := unifiedOf[s.Name]; !ok {
			names = append(names, s.Name)
		}
		unifiedOf[s.Name] = s.Unified
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?, ", len(names)), ", ")
	q := fmt.Sprintf(`SELECT MetricName, uniqExact(ServiceName) FROM (
			SELECT MetricName, ServiceName FROM otel_metrics_sum WHERE MetricName IN (%[1]s) AND TimeUnix > now() - INTERVAL %[2]s
			UNION ALL
			SELECT MetricName, ServiceName FROM otel_metrics_histogram WHERE MetricName IN (%[1]s) AND TimeUnix > now() - INTERVAL %[2]s
		) GROUP BY MetricName`, placeholders, optionalSignalsWindow)
	rows, err := client.Query(ctx, q, append(append([]any{}, names...), names...)...)
	if err != nil {
		logger.Warn("[契约自检] 运行时指标核对查询失败", "err", err)
		return
	}
	services := map[string]uint64{} // 统一名 → 最多几个服务报
	for rows.Next() {
		var name string
		var n uint64
		if rows.Scan(&name, &n) == nil && n > services[unifiedOf[name]] {
			services[unifiedOf[name]] = n
		}
	}
	rows.Close()
	if len(services) == 0 {
		logger.Info("[契约自检] 最近 1 小时没有服务上报运行时指标（服务没接入时正常）")
	} else {
		var got []string
		for u, n := range services {
			got = append(got, fmt.Sprintf("%s(%d)", u, n))
		}
		sort.Strings(got)
		logger.Info("[契约自检] 运行时指标", "统一名(服务数)", strings.Join(got, ","))
	}

	ops := make([]any, len(apm.GenAIInferenceOps))
	for i, op := range apm.GenAIInferenceOps {
		ops[i] = op
	}
	q = fmt.Sprintf(`SELECT uniqExact(ServiceName), count() FROM otel_traces
		WHERE %s IN (%s) AND Timestamp > now() - INTERVAL %s`,
		sqlpart.SpanAttr(apm.GenAIAttrOperationName), strings.TrimSuffix(strings.Repeat("?, ", len(ops)), ", "), optionalSignalsWindow)
	var svcCount, calls uint64
	if err := client.QueryRow(ctx, q, ops...).Scan(&svcCount, &calls); err != nil {
		logger.Warn("[契约自检] 大模型调用核对查询失败", "err", err)
		return
	}
	logger.Info("[契约自检] 大模型调用（问模型的段）", "服务数", svcCount, "段数", calls)
}
