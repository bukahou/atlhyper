package query

import (
	"context"
	"fmt"
	"sort"
	"time"

	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/model/apm"
)

// runtimeNowWindow 「最新值」往回看多久：各 Pod 在这段时间里最后上报的值（上报间隔通常 15–60 秒）
const runtimeNowWindow = 2 * time.Minute

// maxRuntimeNowRows 一轮最多读多少行（服务 × 指标 × Pod × 连接池），远多于正常集群
const maxRuntimeNowRows = 20000

type serviceRuntimeSample struct {
	service, namespace string
	runtimeSample
}

// LatestRuntimeByService 各服务运行时的最新值（协程、堆、连接池；各 Pod 合计），每轮随快照上报，供基线判运行时异常。
// 与服务详情的运行时页签用同一份指标名对照（apm.RuntimeSumSources），只取最近 runtimeNowWindow 里每个 Pod 的最后一个值
func (r *runtimeRepository) LatestRuntimeByService(ctx context.Context) ([]apm.ServiceRuntimeNow, error) {
	names := metricNames(apm.RuntimeSumSources)
	timeConds, timeArgs := traceTimeCondition("TimeUnix", runtimeNowWindow, "", "")
	where := "MetricName IN (" + sqlpart.Placeholders(len(names)) + ")"
	for _, c := range timeConds {
		where += " AND " + c
	}
	args := append(append([]any{}, names...), timeArgs...)
	q := fmt.Sprintf(`
		SELECT ServiceName, %s AS ns, MetricName, `+sqlpart.InstanceExpr()+` AS pod,
		       any(Attributes) AS attrs, argMax(Value, TimeUnix) AS v
		FROM otel_metrics_sum
		WHERE %s
		GROUP BY ServiceName, ns, MetricName, pod, %s
		LIMIT %d`, sqlpart.ServiceNamespaceExpr(""), where, sqlpart.RuntimeSeriesKey, maxRuntimeNowRows)
	rows, err := r.client.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("查各服务运行时最新值: %w", err)
	}
	defer rows.Close()
	var samples []serviceRuntimeSample
	for rows.Next() {
		var s serviceRuntimeSample
		if err := rows.Scan(&s.service, &s.namespace, &s.name, &s.pod, &s.attrs, &s.value); err != nil {
			return nil, fmt.Errorf("读各服务运行时最新值: %w", err)
		}
		samples = append(samples, s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return runtimeNowFromSamples(samples), nil
}

// runtimeNowFromSamples 按服务分开，各自经 aggregateRuntime 对到统一名、各 Pod 合计，再取出协程、堆、各连接池的值
func runtimeNowFromSamples(samples []serviceRuntimeSample) []apm.ServiceRuntimeNow {
	type key struct{ service, namespace string }
	byService := map[key][]runtimeSample{}
	for _, s := range samples {
		k := key{s.service, s.namespace}
		s.runtimeSample.at = time.Time{} // 只要最新值：全部放进同一格
		byService[k] = append(byService[k], s.runtimeSample)
	}
	out := make([]apm.ServiceRuntimeNow, 0, len(byService))
	for k, ss := range byService {
		data := aggregateRuntime(ss, nil)
		now := apm.ServiceRuntimeNow{Service: k.service, Namespace: k.namespace, Language: data.Language}
		pools := map[string]*apm.RuntimePoolNow{}
		for _, ser := range data.Series {
			if len(ser.Points) == 0 {
				continue
			}
			v := ser.Points[len(ser.Points)-1].Value
			switch ser.Metric {
			case apm.RuntimeGoroutines:
				now.Goroutines = &v
			case apm.RuntimeHeapBytes:
				now.HeapBytes = &v
			case apm.RuntimePoolUsed, apm.RuntimePoolMax, apm.RuntimePoolPending:
				p := pools[ser.Pool]
				if p == nil {
					p = &apm.RuntimePoolNow{Name: ser.Pool}
					pools[ser.Pool] = p
				}
				switch ser.Metric {
				case apm.RuntimePoolUsed:
					p.Used = &v
				case apm.RuntimePoolMax:
					p.Max = &v
				case apm.RuntimePoolPending:
					p.Pending = &v
				}
			}
		}
		for _, p := range pools {
			now.Pools = append(now.Pools, *p)
		}
		sort.Slice(now.Pools, func(i, j int) bool { return now.Pools[i].Name < now.Pools[j].Name })
		out = append(out, now)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Namespace != out[j].Namespace {
			return out[i].Namespace < out[j].Namespace
		}
		return out[i].Service < out[j].Service
	})
	return out
}
