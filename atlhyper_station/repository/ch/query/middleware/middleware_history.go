package middleware

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"AtlHyper/atlhyper_station/repository"
	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/atlhyper_station/sdk"
	"AtlHyper/model/metrics"
	"AtlHyper/model/middleware"
)

type middlewareHistoryRepository struct{ client sdk.ClickHouseClient }

// NewMiddlewareHistoryRepository 创建中间件曲线的查询仓库
func NewMiddlewareHistoryRepository(client sdk.ClickHouseClient) repository.MiddlewareHistoryRepository {
	return &middlewareHistoryRepository{client: client}
}

// middlewareHistoryQuery 每条序列每格一行：level 是那一格的平均，rate 是每秒涨多少（累计值才用得上，相邻两点的差算在后一点那一格，
// 变小是重启过、从 0 接着算；隔了三分钟以上的两点之间不算，断了的那段留空）
func middlewareHistoryQuery(stepSec int) string {
	from := func(table, metric, value string) string {
		return fmt.Sprintf(`SELECT ResourceAttributes['k8s.pod.name'] AS pod, %s AS metric, %s AS label,
				toUnixTimestamp64Milli(TimeUnix) AS t, toFloat64(%s) AS v
			FROM %s WHERE ServiceName = '%s' AND ResourceAttributes['k8s.namespace.name'] = ? AND has(?, ResourceAttributes['k8s.pod.name']) AND TimeUnix >= ? AND TimeUnix < ?`,
			metric, middlewareLabel, value, table, middleware.JobName)
	}
	return fmt.Sprintf(`
		SELECT pod, metric, label, intDiv(p.1, %d) * %d AS bucket, avg(p.2) AS level, if(sum(p.4) > 0, sum(p.3) / (sum(p.4) / 1000), -1) AS rate
		FROM (
			SELECT pod, metric, label, arrayJoin(arrayMap((b, a) -> (b.1, b.2, if(b.1 - a.1 > 180000, 0, if(b.2 >= a.2, b.2 - a.2, b.2)), if(b.1 - a.1 > 180000, 0, b.1 - a.1)), points, arrayPushFront(arrayPopBack(points), points[1]))) AS p
			FROM (
				SELECT pod, metric, label, arraySort(groupArray((t, v))) AS points
				FROM (
				%s
				UNION ALL %s
				UNION ALL %s
				UNION ALL %s
				)
				GROUP BY pod, metric, label
			)
		)
		GROUP BY pod, metric, label, bucket
		ORDER BY pod, metric, label, bucket`, stepSec*1000, stepSec,
		from("otel_metrics_gauge", "MetricName", "Value"), from("otel_metrics_sum", "MetricName", "Value"),
		from("otel_metrics_histogram", "concat(MetricName, '_count')", "Count"), from("otel_metrics_histogram", "concat(MetricName, '_sum')", "Sum"))
}

// middlewareBucket 一条序列的一格
type middlewareBucket struct {
	pod, metric, label string
	at                 int64 // Unix 秒
	level              float64
	rate               float64 // 每秒涨多少；只有一个点、断过为负
}

// MiddlewareHistory 见 repository.MiddlewareHistoryRepository
func (r *middlewareHistoryRepository) MiddlewareHistory(ctx context.Context, namespace string, pods []string, from, to time.Time) ([]middleware.Curve, error) {
	var args []any
	for range 4 {
		args = append(args, namespace, pods, from, to)
	}
	rows, err := r.client.Query(ctx, middlewareHistoryQuery(sqlpart.HistoryIntervalSec(to.Sub(from))), args...)
	if err != nil {
		return nil, fmt.Errorf("查中间件的曲线: %w", err)
	}
	defer rows.Close()
	var list []middlewareBucket
	for rows.Next() {
		var b middlewareBucket
		if err := rows.Scan(&b.pod, &b.metric, &b.label, &b.at, &b.level, &b.rate); err != nil {
			return nil, err
		}
		list = append(list, b)
	}
	return middlewareCurves(list), rows.Err()
}

// middlewareCurves 各条序列合成页面看的几条
func middlewareCurves(list []middlewareBucket) []middleware.Curve {
	type spot struct {
		pod string
		at  int64
	}
	sums, seen := map[spot]map[string]float64{}, []spot{}
	counted := map[string]bool{} // 说得出几条失败的：TiDB
	for _, b := range list {
		at := spot{b.pod, b.at}
		if sums[at] == nil {
			sums[at], seen = map[string]float64{}, append(seen, at)
		}
		add := func(key string, v float64) { sums[at][key] += v }
		rate := func(key string) {
			if b.rate >= 0 {
				add(key, b.rate)
			}
		}
		switch b.metric {
		case middleware.MetricRedisMemory, middleware.MetricMemory:
			add(middleware.CurveMemory, b.level)
		case middleware.MetricRedisConnections, middleware.MetricTiDBConnections:
			add(middleware.CurveConnections, b.level)
		case middleware.MetricRedisCommands:
			rate(middleware.CurveCommands)
		case middleware.MetricPostgresBackends:
			add(middleware.CurveConnections, b.level)
		case middleware.MetricMySQLThreads:
			if b.label == middleware.ThreadsConnected {
				add(middleware.CurveConnections, b.level)
			}
		case middleware.MetricPostgresCommits:
			rate(middleware.CurveCommits)
		case middleware.MetricMySQLQueries:
			rate(middleware.CurveQueries)
		case middleware.MetricPostgresSize:
			add(middleware.CurveSize, b.level)
		case middleware.MetricMySQLBufferUsed:
			add(middleware.CurveBuffer, b.level)
		case middleware.MetricRedisEvicted:
			b.rate *= 60
			rate(middleware.CurveEvicted)
		case middleware.MetricTiDBQueries:
			counted[b.pod] = true
			if rate(middleware.CurveQueries); b.label == middleware.ResultError {
				rate("failed")
			}
		case middleware.MetricPDCluster:
			if b.label == middleware.PDUsed {
				add(middleware.CurveStorage, b.level)
			}
		case middleware.MetricRedisHits, middleware.MetricPostgresBlocksHit:
			rate("hit")
		case middleware.MetricRedisMisses, middleware.MetricPostgresBlocksRead:
			rate("missed")
		case middleware.DurationCount, middleware.DurationSum:
			rate(b.metric)
		}
	}
	slices.SortFunc(seen, func(a, b spot) int { return cmp.Or(cmp.Compare(a.pod, b.pod), cmp.Compare(a.at, b.at)) })
	curves := map[[2]string]*middleware.Curve{}
	put := func(pod, key string, at int64, v float64) {
		id := [2]string{pod, key}
		if curves[id] == nil {
			curves[id] = &middleware.Curve{Pod: pod, Key: key}
		}
		curves[id].Points = append(curves[id].Points, metrics.Point{Timestamp: time.Unix(at, 0).UTC(), Value: sqlpart.RoundTo(v, 2)})
	}
	storage := map[int64]float64{}
	for _, at := range seen {
		got := sums[at]
		for _, key := range []string{middleware.CurveMemory, middleware.CurveConnections, middleware.CurveCommands, middleware.CurveEvicted, middleware.CurveQueries,
			middleware.CurveCommits, middleware.CurveSize, middleware.CurveBuffer} {
			if v, ok := got[key]; ok {
				put(at.pod, key, at.at, v)
			}
		}
		// 一次都没有的那一格，占比与平均算不出来，留空
		if read := got["hit"] + got["missed"]; read > 0 {
			put(at.pod, middleware.CurveHitPct, at.at, 100*got["hit"]/read)
		}
		if n := got[middleware.DurationCount]; n > 0 {
			put(at.pod, middleware.CurveAvgMs, at.at, 1000*got[middleware.DurationSum]/n)
		}
		if n := got[middleware.CurveQueries]; n > 0 && counted[at.pod] {
			put(at.pod, middleware.CurveFailedPct, at.at, 100*got["failed"]/n)
		}
		if v, ok := got[middleware.CurveStorage]; ok { // 换主的那一格两个 PD 都说过，说的是同一套，取大的
			storage[at.at] = max(storage[at.at], v)
		}
	}
	for at, v := range storage {
		put("", middleware.CurveStorage, at, v)
	}
	out := []middleware.Curve{}
	for _, c := range curves {
		slices.SortFunc(c.Points, func(a, b metrics.Point) int { return a.Timestamp.Compare(b.Timestamp) })
		out = append(out, *c)
	}
	slices.SortFunc(out, func(a, b middleware.Curve) int { return cmp.Or(cmp.Compare(a.Pod, b.Pod), cmp.Compare(a.Key, b.Key)) })
	return out
}
