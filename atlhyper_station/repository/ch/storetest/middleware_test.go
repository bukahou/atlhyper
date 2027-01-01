//go:build realstore

package storetest

import (
	"context"
	"slices"
	"testing"
	"time"

	middlewarequery "AtlHyper/atlhyper_station/repository/ch/query/middleware"
	"AtlHyper/atlhyper_station/sdk"
	"AtlHyper/model/middleware"
)

const (
	redisPod = "cache-0"
	tidbPod  = "main-tidb-a"
)

// sendMiddleware 采集器收来的中间件指标：一分钟一次、一共四次，命令数在第三次之前重启过，从 0 再数起
func sendMiddleware(t testing.TB, now time.Time) {
	t.Helper()
	from := func(pod string) map[string]any {
		return map[string]any{"service.name": middleware.JobName, "k8s.namespace.name": namespace, "k8s.pod.name": pod}
	}
	commands := []float64{1000, 1600, 200, 500} // 涨了 600，重启后 200，又涨 300
	for i, total := range commands {
		at, step := now.Add(time.Duration(i-len(commands)+1)*time.Minute), float64(i+1)
		send(t, "metrics", object{"resourceMetrics": []object{
			metricsOf(from(redisPod), []object{
				gauge(middleware.MetricRedisConnections, 10*step, at, nil), sum(middleware.MetricRedisCommands, total, at, nil),
			}),
			metricsOf(from(tidbPod), []object{
				sum(middleware.MetricTiDBQueries, 100*step, at, map[string]any{"result": "OK"}), sum(middleware.MetricTiDBQueries, 2*step, at, map[string]any{"result": middleware.ResultError}),
				gauge(middleware.MetricTiKVStore, 300, at, map[string]any{"type": middleware.TiKVCapacity}), gauge(middleware.MetricTiKVStore, 200, at, map[string]any{"type": middleware.TiKVAvailable}),
				histogram(middleware.MetricTiDBDuration, 50*(i+1), at, nil),
			}),
			// 同样的名字、不是采集器收的，与没有写 Pod 的：都不算
			metricsOf(map[string]any{"service.name": service, "k8s.namespace.name": namespace, "k8s.pod.name": redisPod}, []object{gauge(middleware.MetricRedisConnections, 9999, at, nil)}),
			metricsOf(map[string]any{"service.name": middleware.JobName}, []object{gauge(middleware.MetricRedisConnections, 8888, at, nil)}),
		}})
	}
}

// checkMiddleware 送进去的几条，查出来最后是多少、涨了多少、隔了多久都对得上
func checkMiddleware(t *testing.T, client sdk.ClickHouseClient) {
	samples, err := middlewarequery.NewMiddlewareRepository(client).RecentSamples(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	type numbers struct{ last, grown float64 }
	got := map[string]numbers{}
	for pod, list := range samples {
		if pod.Namespace != namespace {
			t.Errorf("多出来的命名空间 %q", pod.Namespace)
		}
		for _, s := range list {
			got[pod.Name+" "+s.Metric+" "+s.Label] = numbers{s.Last, s.Grown}
			if s.Over != 3*time.Minute || time.Since(s.At).Abs() > 10*time.Minute {
				t.Errorf("%s %s：隔了 %v，最后一次在 %v", pod.Name, s.Metric, s.Over, s.At)
			}
		}
	}
	want := map[string]numbers{
		redisPod + " " + middleware.MetricRedisConnections + " ":                    {40, 30},
		redisPod + " " + middleware.MetricRedisCommands + " ":                       {500, 1100},
		tidbPod + " " + middleware.MetricTiDBQueries + " OK":                        {400, 300},
		tidbPod + " " + middleware.MetricTiDBQueries + " " + middleware.ResultError: {8, 6},
		tidbPod + " " + middleware.MetricTiKVStore + " " + middleware.TiKVCapacity:  {300, 0},
		tidbPod + " " + middleware.MetricTiKVStore + " " + middleware.TiKVAvailable: {200, 0},
		tidbPod + " " + middleware.DurationCount + " ":                              {200, 150},
		tidbPod + " " + middleware.DurationSum + " ":                                {4, 3},
	}
	for key, w := range want {
		g, ok := got[key]
		if !ok || (g.last-w.last) > 1e-6 || (w.last-g.last) > 1e-6 || (g.grown-w.grown) > 1e-6 || (w.grown-g.grown) > 1e-6 {
			t.Errorf("%s：得到 %+v，要 %+v", key, g, w)
		}
	}
	if len(got) != len(want) {
		t.Errorf("一共 %d 条，要 %d 条：%v", len(got), len(want), got)
	}
}

// evictedPerHour 之前几个整点小时里 Redis 各淘汰了几个：每分钟 10、20、100 个
var evictedPerHour = []float64{600, 1200, 6000}

// sendUsualEvicted 平时淘汰多少看的是一小时以前的：从两个整点之前往前，每个小时送两次，累计的数一直往上
func sendUsualEvicted(t testing.TB, now time.Time) {
	t.Helper()
	total := 0.0
	at := func(moment time.Time) {
		send(t, "metrics", object{"resourceMetrics": []object{metricsOf(
			map[string]any{"service.name": middleware.JobName, "k8s.namespace.name": namespace, "k8s.pod.name": redisPod},
			[]object{sum(middleware.MetricRedisEvicted, total, moment, nil)})}})
	}
	for i, evicted := range evictedPerHour {
		hour := now.Truncate(time.Hour).Add(-time.Duration(len(evictedPerHour)+1-i) * time.Hour)
		at(hour.Add(5 * time.Minute))
		total += evicted
		at(hour.Add(55 * time.Minute))
	}
}

// checkUsualEvicted 三个小时都算进去了；取的是最忙的那几个小时，不是平均
func checkUsualEvicted(t *testing.T, client sdk.ClickHouseClient) {
	usual, err := middlewarequery.NewMiddlewareRepository(client).UsualEvicted(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	one, ok := usual[middleware.PodRef{Namespace: namespace, Name: redisPod}]
	if !ok || len(usual) != 1 || one.Hours != len(evictedPerHour) || one.PerMinute <= 50 || one.PerMinute > 100 {
		t.Errorf("平时淘汰多少：%+v", usual)
	}
}

// checkMiddlewareCalls 应用连数据库的那几段，查出来是谁、连的哪个地址、用的哪个库
func checkMiddlewareCalls(t *testing.T, client sdk.ClickHouseClient) {
	calls, err := middlewarequery.NewMiddlewareRepository(client).RecentCalls(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 {
		t.Fatalf("一共 %d 行，要一行：%+v", len(calls), calls)
	}
	c := calls[0]
	if c.Service != service || c.System != "mysql" || c.Host != "mysql.shop.svc.cluster.local" || c.Port != "3306" || !slices.Equal(c.Databases, []string{"shop"}) {
		t.Errorf("谁连的哪一处：%+v", c)
	}
	if c.Count == 0 || c.Errors != 0 || c.PerSecond <= 0 || c.AvgMs <= 0 || c.P95Ms < c.AvgMs {
		t.Errorf("次数与耗时：%+v", c)
	}
}

// checkMiddlewareHistory 连接数四次都在；命令数的头一次算不出每秒多少，中间重启过的那一次从 0 接着算
func checkMiddlewareHistory(t *testing.T, client sdk.ClickHouseClient) {
	curves, err := middlewarequery.NewMiddlewareHistoryRepository(client).MiddlewareHistory(context.Background(), namespace, []string{redisPod}, time.Now().Add(-time.Hour), time.Now().Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][]float64{}
	for _, c := range curves {
		if c.Pod != redisPod {
			t.Errorf("多出来的 Pod %q", c.Pod)
		}
		for _, p := range c.Points {
			got[c.Key] = append(got[c.Key], p.Value)
		}
	}
	if want := []float64{10, 20, 30, 40}; !slices.Equal(got[middleware.CurveConnections], want) {
		t.Errorf("连接 %v，要 %v", got[middleware.CurveConnections], want)
	}
	if want := []float64{10, 3.33, 5}; !slices.Equal(got[middleware.CurveCommands], want) {
		t.Errorf("每秒命令 %v，要 %v", got[middleware.CurveCommands], want)
	}
}
