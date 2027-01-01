package middleware

import (
	"context"
	"fmt"

	"AtlHyper/model/middleware"
)

// usualEvictedQuery 一小时涨了多少按那一小时里最大与最小的差算；重启过的那一小时差得不对，取 95 分位时影响不到
var usualEvictedQuery = fmt.Sprintf(`
	SELECT ns, pod, quantile(0.95)(perMinute) AS usual, count() AS hours
	FROM (
		SELECT ResourceAttributes['k8s.namespace.name'] AS ns, ResourceAttributes['k8s.pod.name'] AS pod, toStartOfHour(TimeUnix) AS hour, (max(Value) - min(Value)) / 60 AS perMinute
		FROM otel_metrics_sum
		WHERE ServiceName = '%s' AND MetricName = '%s' AND TimeUnix >= now() - INTERVAL %d DAY AND TimeUnix < now() - INTERVAL 1 HOUR
		GROUP BY ns, pod, hour
	)
	WHERE pod != ''
	GROUP BY ns, pod
	ORDER BY ns, pod`, middleware.JobName, middleware.MetricRedisEvicted, middleware.UsualDays)

// UsualEvicted 见 repository.MiddlewareRepository
func (r *middlewareRepository) UsualEvicted(ctx context.Context) (map[middleware.PodRef]middleware.Usual, error) {
	rows, err := r.client.Query(ctx, usualEvictedQuery)
	if err != nil {
		return nil, fmt.Errorf("查平时淘汰多少: %w", err)
	}
	defer rows.Close()
	out := map[middleware.PodRef]middleware.Usual{}
	for rows.Next() {
		var pod middleware.PodRef
		var usual middleware.Usual
		var hours uint64
		if err := rows.Scan(&pod.Namespace, &pod.Name, &usual.PerMinute, &hours); err != nil {
			return nil, err
		}
		usual.Hours = int(hours)
		out[pod] = usual
	}
	return out, rows.Err()
}
