// capacity_usage.go 容量的「申请的和实际用的」要的原料：各容器在窗口内的 P95 与最大值，与最近一天被限流的情况。
package query

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/common/metricnames"
	"AtlHyper/model/metrics"
)

// containerUsageQuery 各容器在窗口内的 P95 与最大值（kubeletstats 每 30 秒一个点），
// 以及 CPU、内存各自有读数的整点小时（小时号 = Unix 秒 / 3600；同一次扫描里算，每组最多 maxHours 个，窗口有多少小时就够）
func containerUsageQuery(maxHours int) string {
	hour := `toUInt64(intDiv(toUnixTimestamp(TimeUnix), 3600))`
	return `
		SELECT ResourceAttributes['` + metricnames.KubeletAttrNamespace + `'] AS ns,
		       ResourceAttributes['` + metricnames.KubeletAttrPod + `'] AS pod,
		       ResourceAttributes['` + metricnames.KubeletAttrContainer + `'] AS ctr,
		       quantileIf(0.95)(Value, MetricName = '` + metricnames.KubeletContainerCPU + `') AS cpu_p95,
		       maxIf(Value, MetricName = '` + metricnames.KubeletContainerCPU + `') AS cpu_max,
		       quantileIf(0.95)(Value, MetricName = '` + metricnames.KubeletContainerMemory + `') AS mem_p95,
		       maxIf(Value, MetricName = '` + metricnames.KubeletContainerMemory + `') AS mem_max,
		       min(TimeUnix) AS first_at,
		       max(TimeUnix) AS last_at,
		       groupUniqArrayIf(` + fmt.Sprint(maxHours) + `)(` + hour + `, MetricName = '` + metricnames.KubeletContainerCPU + `') AS cpu_hours,
		       groupUniqArrayIf(` + fmt.Sprint(maxHours) + `)(` + hour + `, MetricName = '` + metricnames.KubeletContainerMemory + `') AS mem_hours
		FROM otel_metrics_gauge
		WHERE MetricName IN ('` + metricnames.KubeletContainerCPU + `', '` + metricnames.KubeletContainerMemory + `')
		  AND TimeUnix >= now() - INTERVAL ? SECOND
		  AND ResourceAttributes['` + metricnames.KubeletAttrContainer + `'] != ''
		GROUP BY ns, pod, ctr
		ORDER BY ns, pod, ctr
		LIMIT ` + fmt.Sprint(capacityUsageLimit)
}

// CapacityUsage 见 repository.CapacityQueryRepository；带上最近一天各容器被限流的情况（另查一次）
func (r *capacityRepository) CapacityUsage(ctx context.Context, since time.Duration) ([]metrics.ContainerUsage, error) {
	rows, err := r.client.Query(ctx, containerUsageQuery(usageMaxHours(since)), sqlpart.SinceSeconds(since))
	if err != nil {
		return nil, fmt.Errorf("查容器的实际用量: %w", err)
	}
	defer rows.Close()
	out := []metrics.ContainerUsage{}
	for rows.Next() {
		var u metrics.ContainerUsage
		var cpuP95, cpuMax, memP95, memMax float64
		var first, last time.Time
		var cpuHours, memHours []uint64
		if err := rows.Scan(&u.Namespace, &u.Pod, &u.Container, &cpuP95, &cpuMax, &memP95, &memMax, &first, &last, &cpuHours, &memHours); err != nil {
			return nil, err
		}
		u.CPUP95, u.CPUMax, u.MemP95, u.MemMax = cpuP95, cpuMax, int64(memP95), int64(memMax)
		u.FirstAt, u.LastAt = first.UTC().Format(time.RFC3339), last.UTC().Format(time.RFC3339)
		u.Sampled = &metrics.UsageSampled{CPU: HourSpans(cpuHours), Memory: HourSpans(memHours)}
		out = append(out, u)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	r.addUsageThrottling(ctx, out)
	return out, nil
}
