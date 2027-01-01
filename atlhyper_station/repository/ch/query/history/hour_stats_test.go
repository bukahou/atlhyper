package history

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_station/repository"
	"AtlHyper/atlhyper_station/repository/ch/query/querytest"
	"AtlHyper/model/apm"
	"AtlHyper/model/command"
	"AtlHyper/model/log"
)

func hourRange(from, to time.Time) command.HourRange { return command.HourRange{From: from, To: to} }

// 每份的行读成可以相加的统计：耗时分布能算出分位数，工作负载、最近一个慢请求照带
func TestTraceHours_Reads(t *testing.T) {
	b := func(ms uint64) uint16 { return apm.LatencyBucketOf(ms * 1e6) }
	stats := []any{uint64(3), uint64(1), uint64(130e6), uint64(10e6), uint64(100e6), []uint16{b(10), b(20), b(100)}, []uint64{1, 1, 1}, 30.04}
	row := func(before, after []any) []any { return append(append(before, stats...), after...) }
	client := &querytest.CannedRows{ByText: map[string][][]any{
		"maxIf(Timestamp": {row([]any{querytest.TestHour, "checkout", "shop", "prod"}, []any{"checkout", "shop", "Deployment/checkout", "checkout-1", querytest.TestHour.Add(time.Minute), time.Unix(0, 0)})},
		"AS operation":    {row([]any{querytest.TestHour, "checkout", "shop", "prod", "GET /orders/{id}"}, nil)},
		"AS srcName":      {row([]any{querytest.TestHour, "shop", "gateway", "", "shop", "checkout", "prod"}, nil)},
		"AS errAll":       {row([]any{querytest.TestHour, "checkout", "shop", "prod", "shop", "postgresql", "orders", "", "", ""}, []any{uint64(2)})},
		"count() AS n\n":  {{querytest.TestHour, uint64(40)}, {querytest.TestHour.Add(-time.Hour), uint64(30)}},
	}}
	got, err := NewHourStatsRepository(client).TraceHours(context.Background(), repository.HourStatsQuery{
		Parts:  []string{apm.HourPartCounts, apm.HourPartServices, apm.HourPartOperations, apm.HourPartCalls},
		Ranges: []command.HourRange{hourRange(querytest.TestHour.Add(-time.Hour), querytest.TestHour.Add(time.Hour))},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Scheme != apm.HourStatsScheme || got.Truncated {
		t.Errorf("版本 %d，截断 %v", got.Scheme, got.Truncated)
	}
	if want := []apm.HourCount{{Hour: querytest.TestHour.Unix() - 3600, Count: 30}, {Hour: querytest.TestHour.Unix(), Count: 40}}; !reflect.DeepEqual(got.Counts, want) {
		t.Errorf("每小时的个数：%+v", got.Counts)
	}
	if len(got.Services) != 1 || len(got.Operations) != 1 || len(got.Edges) != 1 || len(got.Clients) != 1 {
		t.Fatalf("各份的行数：%d %d %d %d", len(got.Services), len(got.Operations), len(got.Edges), len(got.Clients))
	}
	s := got.Services[0]
	if s.Hour != querytest.TestHour.Unix() || s.Name != "checkout" || s.Count != 3 || s.Errors != 1 || s.WorkloadRef != "Deployment/checkout" ||
		s.LatestNs != querytest.TestHour.Add(time.Minute).UnixNano() || s.LatestSlowNs != 0 {
		t.Errorf("服务：%+v", s)
	}
	var c apm.LatencyCounts
	if err := c.Add(s.Latency, s.MinNs, s.MaxNs); err != nil || apm.RoundTo(c.QuantileMs(1), 0) != 100 {
		t.Errorf("耗时分布：%v，最长 %v", err, c.QuantileMs(1))
	}
	if s.Estimated != 30 { // 只送来一成：收到 3 个，一共约 30 个
		t.Errorf("估计一共 %v 个", s.Estimated)
	}
	if o := got.Operations[0]; o.Operation != "GET /orders/{id}" || o.Service != "checkout" || o.SumNs != 130e6 {
		t.Errorf("接口：%+v", o)
	}
	if e := got.Edges[0]; e.Source != "gateway" || e.Target != "checkout" || e.TargetEnvironment != "prod" || e.Count != 3 {
		t.Errorf("服务之间的调用：%+v", e)
	}
	if c := got.Clients[0]; c.DBSystem != "postgresql" || c.K8sNamespace != "shop" || c.ErrorSpans != 2 || c.Errors != 1 {
		t.Errorf("调用一侧：%+v", c)
	}
	// 个数先数：之后几份读到的只会不少于它
	if !strings.Contains(client.Queries[0], "count() AS n\n") {
		t.Errorf("第一条不是数个数的：%s", client.Queries[0])
	}
}

// 每条都带时间范围与行数上限；没人等的少用几个核、一份一份来；查调用方时父段往前多看一会儿
func TestTraceHours_Bounded(t *testing.T) {
	client := &querytest.CannedRows{}
	from, to := querytest.TestHour, querytest.TestHour.Add(time.Hour)
	q := repository.HourStatsQuery{Parts: []string{apm.HourPartCounts, apm.HourPartServices, apm.HourPartOperations, apm.HourPartCalls},
		Ranges: []command.HourRange{hourRange(from, to), hourRange(from.Add(-48*time.Hour), to.Add(-48*time.Hour))}, Background: true}
	if _, err := NewHourStatsRepository(client).TraceHours(context.Background(), q); err != nil {
		t.Fatal(err)
	}
	if len(client.Queries) != 5 {
		t.Fatalf("发了 %d 条查询", len(client.Queries))
	}
	for i, query := range client.Queries {
		for _, must := range []string{"((Timestamp >= ? AND Timestamp < ?) OR (Timestamp >= ? AND Timestamp < ?))", "LIMIT 20000", "SETTINGS max_threads = 2"} {
			if !strings.Contains(query, must) {
				t.Errorf("缺 %q：%s", must, query)
			}
		}
		if n := strings.Count(query, "?"); n != len(client.Args[i]) {
			t.Errorf("占位符 %d 个、参数 %d 个：%s", n, len(client.Args[i]), query)
		}
		if strings.Contains(query, "AS srcName") {
			if len(client.Args[i]) != 8 || !client.Args[i][4].(time.Time).Equal(from.Add(-hourParentSlack)) || !client.Args[i][5].(time.Time).Equal(to.Add(hourClockSkew)) {
				t.Errorf("父段的时间范围：%v", client.Args[i])
			}
		}
	}
	client.Queries = nil
	q.Background = false
	if _, err := NewHourStatsRepository(client).TraceHours(context.Background(), q); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(client.Queries, "\n"), "SETTINGS") {
		t.Error("有人在等的查询不该限核数")
	}
}

// 行数到了上限标截断；一行读不了、查询失败都是这一次失败，⛔ 不少算一截
func TestTraceHours_NeverPartial(t *testing.T) {
	q := repository.HourStatsQuery{Parts: []string{apm.HourPartOperations}, Ranges: []command.HourRange{hourRange(querytest.TestHour, querytest.TestHour.Add(time.Hour))}}
	one := []any{querytest.TestHour, "checkout", "shop", "", "GET /", uint64(1), uint64(0), uint64(1e6), uint64(1e6), uint64(1e6), []uint16{320}, []uint64{1}, 1.0}
	full := make([][]any, maxHourRows)
	for i := range full {
		full[i] = one
	}
	got, err := NewHourStatsRepository(&querytest.CannedRows{ByText: map[string][][]any{"AS operation": full}}).TraceHours(context.Background(), q)
	if err != nil || !got.Truncated {
		t.Errorf("到了上限：截断 %v，%v", got.Truncated, err)
	}
	if got.Operations[0].Estimated != 0 {
		t.Errorf("没有采样的不带估计：%v", got.Operations[0].Estimated)
	}
	broken := append([]any{}, one...)
	broken[11] = []uint64{1, 2}
	if _, err := NewHourStatsRepository(&querytest.CannedRows{ByText: map[string][][]any{"AS operation": {one, broken}}}).TraceHours(context.Background(), q); !errors.Is(err, apm.ErrLatencyCounts) {
		t.Errorf("有一行读不了：%v", err)
	}
	down := errors.New("connection refused")
	if _, err := NewHourStatsRepository(&querytest.CannedRows{Fail: down}).TraceHours(context.Background(), q); !errors.Is(err, down) {
		t.Errorf("查询失败：%v", err)
	}
}

func TestLogHours(t *testing.T) {
	client := &querytest.CannedRows{ByText: map[string][][]any{
		"AS severity":           {{querytest.TestHour, "checkout", "shop", "prod", "ERROR", uint64(7)}},
		"AS hour, count() AS n": {{querytest.TestHour, uint64(9)}},
	}}
	got, err := NewHourStatsRepository(client).LogHours(context.Background(), repository.HourStatsQuery{
		Parts: []string{log.HourPartLevels, log.HourPartCounts}, Ranges: []command.HourRange{hourRange(querytest.TestHour, querytest.TestHour.Add(time.Hour))}})
	if err != nil {
		t.Fatal(err)
	}
	want := &log.HourStats{Scheme: log.HourStatsScheme, Counts: []log.HourLogCount{{Hour: querytest.TestHour.Unix(), Count: 9}},
		Levels: []log.HourLogs{{Hour: querytest.TestHour.Unix(), Service: "checkout", Namespace: "shop", Environment: "prod", Severity: "ERROR", Count: 7}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("日志：%+v", got)
	}
	if !strings.Contains(client.Queries[0], "FROM otel_logs") || !strings.Contains(client.Queries[1], "FROM otel_logs") {
		t.Errorf("查的表：%v", client.Queries)
	}
}
