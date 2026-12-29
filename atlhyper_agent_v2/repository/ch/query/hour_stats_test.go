package query

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/log"
)

// cannedRows 按查询里的一段文字给出准备好的行（列的类型与 ClickHouse 驱动给的相同，含数组列）
type cannedRows struct {
	byText map[string][][]any
	fail   error

	mu      sync.Mutex
	queries []string
	args    [][]any
}

func (c *cannedRows) Query(_ context.Context, q string, args ...any) (sdk.Rows, error) {
	if err := refusedByDriver(q, args); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.queries, c.args = append(c.queries, q), append(c.args, args)
	if c.fail != nil {
		return nil, c.fail
	}
	var matched []string
	for text := range c.byText {
		if strings.Contains(q, text) {
			matched = append(matched, text)
		}
	}
	switch len(matched) {
	case 0:
		return &rowSet{}, nil
	case 1:
		return &rowSet{rows: c.byText[matched[0]]}, nil
	default: // 遍历 map 的先后是随机的：不挑一份，免得时好时坏
		return nil, fmt.Errorf("一条查询对上了 %d 份准备好的行：%q", len(matched), matched)
	}
}
func (c *cannedRows) QueryRow(context.Context, string, ...any) sdk.Row { return nil }
func (c *cannedRows) Ping(context.Context) error                       { return nil }
func (c *cannedRows) Close() error                                     { return nil }

type rowSet struct {
	rows [][]any
	at   int
}

func (r *rowSet) Next() bool   { r.at++; return r.at <= len(r.rows) }
func (r *rowSet) Err() error   { return nil }
func (r *rowSet) Close() error { return nil }
func (r *rowSet) Scan(dest ...any) error {
	row := r.rows[r.at-1]
	if len(row) != len(dest) {
		return fmt.Errorf("%d 列，要读 %d 列", len(row), len(dest))
	}
	for i, d := range dest {
		to, from := reflect.ValueOf(d).Elem(), reflect.ValueOf(row[i])
		if !from.CanConvert(to.Type()) || from.Kind() == reflect.Slice != (to.Kind() == reflect.Slice) {
			return fmt.Errorf("第 %d 列：%T 读不进 %T", i, row[i], d)
		}
		to.Set(from.Convert(to.Type()))
	}
	return nil
}

var testHour = time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)

func hourRange(from, to time.Time) command.HourRange { return command.HourRange{From: from, To: to} }

// 每份的行读成可以相加的统计：耗时分布能算出分位数，工作负载、最近一个慢请求照带
func TestTraceHours_Reads(t *testing.T) {
	b := func(ms uint64) uint16 { return apm.LatencyBucketOf(ms * 1e6) }
	stats := []any{uint64(3), uint64(1), uint64(130e6), uint64(10e6), uint64(100e6), []uint16{b(10), b(20), b(100)}, []uint64{1, 1, 1}, 30.04}
	row := func(before, after []any) []any { return append(append(before, stats...), after...) }
	client := &cannedRows{byText: map[string][][]any{
		"maxIf(Timestamp": {row([]any{testHour, "checkout", "shop", "prod"}, []any{"checkout", "shop", "Deployment/checkout", "checkout-1", testHour.Add(time.Minute), time.Unix(0, 0)})},
		"AS operation":    {row([]any{testHour, "checkout", "shop", "prod", "GET /orders/{id}"}, nil)},
		"AS srcName":      {row([]any{testHour, "shop", "gateway", "", "shop", "checkout", "prod"}, nil)},
		"AS errAll":       {row([]any{testHour, "checkout", "shop", "prod", "shop", "postgresql", "orders", "", "", ""}, []any{uint64(2)})},
		"count() AS n\n":  {{testHour, uint64(40)}, {testHour.Add(-time.Hour), uint64(30)}},
	}}
	got, err := NewHourStatsRepository(client).TraceHours(context.Background(), repository.HourStatsQuery{
		Parts:  []string{apm.HourPartCounts, apm.HourPartServices, apm.HourPartOperations, apm.HourPartCalls},
		Ranges: []command.HourRange{hourRange(testHour.Add(-time.Hour), testHour.Add(time.Hour))},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Scheme != apm.HourStatsScheme || got.Truncated {
		t.Errorf("版本 %d，截断 %v", got.Scheme, got.Truncated)
	}
	if want := []apm.HourCount{{Hour: testHour.Unix() - 3600, Count: 30}, {Hour: testHour.Unix(), Count: 40}}; !reflect.DeepEqual(got.Counts, want) {
		t.Errorf("每小时的个数：%+v", got.Counts)
	}
	if len(got.Services) != 1 || len(got.Operations) != 1 || len(got.Edges) != 1 || len(got.Clients) != 1 {
		t.Fatalf("各份的行数：%d %d %d %d", len(got.Services), len(got.Operations), len(got.Edges), len(got.Clients))
	}
	s := got.Services[0]
	if s.Hour != testHour.Unix() || s.Name != "checkout" || s.Count != 3 || s.Errors != 1 || s.WorkloadRef != "Deployment/checkout" ||
		s.LatestNs != testHour.Add(time.Minute).UnixNano() || s.LatestSlowNs != 0 {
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
	if !strings.Contains(client.queries[0], "count() AS n\n") {
		t.Errorf("第一条不是数个数的：%s", client.queries[0])
	}
}

// 每条都带时间范围与行数上限；没人等的少用几个核、一份一份来；查调用方时父段往前多看一会儿
func TestTraceHours_Bounded(t *testing.T) {
	client := &cannedRows{}
	from, to := testHour, testHour.Add(time.Hour)
	q := repository.HourStatsQuery{Parts: []string{apm.HourPartCounts, apm.HourPartServices, apm.HourPartOperations, apm.HourPartCalls},
		Ranges: []command.HourRange{hourRange(from, to), hourRange(from.Add(-48*time.Hour), to.Add(-48*time.Hour))}, Background: true}
	if _, err := NewHourStatsRepository(client).TraceHours(context.Background(), q); err != nil {
		t.Fatal(err)
	}
	if len(client.queries) != 5 {
		t.Fatalf("发了 %d 条查询", len(client.queries))
	}
	for i, query := range client.queries {
		for _, must := range []string{"((Timestamp >= ? AND Timestamp < ?) OR (Timestamp >= ? AND Timestamp < ?))", "LIMIT 20000", "SETTINGS max_threads = 2"} {
			if !strings.Contains(query, must) {
				t.Errorf("缺 %q：%s", must, query)
			}
		}
		if n := strings.Count(query, "?"); n != len(client.args[i]) {
			t.Errorf("占位符 %d 个、参数 %d 个：%s", n, len(client.args[i]), query)
		}
		if strings.Contains(query, "AS srcName") {
			if len(client.args[i]) != 8 || !client.args[i][4].(time.Time).Equal(from.Add(-hourParentSlack)) || !client.args[i][5].(time.Time).Equal(to.Add(hourClockSkew)) {
				t.Errorf("父段的时间范围：%v", client.args[i])
			}
		}
	}
	client.queries = nil
	q.Background = false
	if _, err := NewHourStatsRepository(client).TraceHours(context.Background(), q); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(client.queries, "\n"), "SETTINGS") {
		t.Error("有人在等的查询不该限核数")
	}
}

// 行数到了上限标截断；一行读不了、查询失败都是这一次失败，⛔ 不少算一截
func TestTraceHours_NeverPartial(t *testing.T) {
	q := repository.HourStatsQuery{Parts: []string{apm.HourPartOperations}, Ranges: []command.HourRange{hourRange(testHour, testHour.Add(time.Hour))}}
	one := []any{testHour, "checkout", "shop", "", "GET /", uint64(1), uint64(0), uint64(1e6), uint64(1e6), uint64(1e6), []uint16{320}, []uint64{1}, 1.0}
	full := make([][]any, maxHourRows)
	for i := range full {
		full[i] = one
	}
	got, err := NewHourStatsRepository(&cannedRows{byText: map[string][][]any{"AS operation": full}}).TraceHours(context.Background(), q)
	if err != nil || !got.Truncated {
		t.Errorf("到了上限：截断 %v，%v", got.Truncated, err)
	}
	if got.Operations[0].Estimated != 0 {
		t.Errorf("没有采样的不带估计：%v", got.Operations[0].Estimated)
	}
	broken := append([]any{}, one...)
	broken[11] = []uint64{1, 2}
	if _, err := NewHourStatsRepository(&cannedRows{byText: map[string][][]any{"AS operation": {one, broken}}}).TraceHours(context.Background(), q); !errors.Is(err, apm.ErrLatencyCounts) {
		t.Errorf("有一行读不了：%v", err)
	}
	down := errors.New("connection refused")
	if _, err := NewHourStatsRepository(&cannedRows{fail: down}).TraceHours(context.Background(), q); !errors.Is(err, down) {
		t.Errorf("查询失败：%v", err)
	}
}

func TestLogHours(t *testing.T) {
	client := &cannedRows{byText: map[string][][]any{
		"AS severity":           {{testHour, "checkout", "shop", "prod", "ERROR", uint64(7)}},
		"AS hour, count() AS n": {{testHour, uint64(9)}},
	}}
	got, err := NewHourStatsRepository(client).LogHours(context.Background(), repository.HourStatsQuery{
		Parts: []string{log.HourPartLevels, log.HourPartCounts}, Ranges: []command.HourRange{hourRange(testHour, testHour.Add(time.Hour))}})
	if err != nil {
		t.Fatal(err)
	}
	want := &log.HourStats{Scheme: log.HourStatsScheme, Counts: []log.HourLogCount{{Hour: testHour.Unix(), Count: 9}},
		Levels: []log.HourLogs{{Hour: testHour.Unix(), Service: "checkout", Namespace: "shop", Environment: "prod", Severity: "ERROR", Count: 7}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("日志：%+v", got)
	}
	if !strings.Contains(client.queries[0], "FROM otel_logs") || !strings.Contains(client.queries[1], "FROM otel_logs") {
		t.Errorf("查的表：%v", client.queries)
	}
}

// 找「有没有这个属性」的条件先问键：ClickHouse 按跳数索引整块跳过没有的，不必读出每一行的整份属性
func TestHasKeyBeforeValue(t *testing.T) {
	calls, _ := buildGenAICallsQuery(repository.GenAIQueryOptions{Since: 7 * 24 * time.Hour})
	logs, _ := errorLogsSubquery("", nil, []timeRange{{testHour, testHour.Add(time.Hour)}})
	for name, c := range map[string]struct{ query, must string }{
		"调用大模型的段": {calls, "mapContains(SpanAttributes, 'gen_ai.operation.name') AND SpanAttributes['gen_ai.operation.name'] != ''"},
		"带异常的日志":  {logs, "(mapContains(LogAttributes, 'exception.type') OR mapContains(LogAttributes, 'exception.message')) AND (LogAttributes['exception.type'] != ''"},
	} {
		if !strings.Contains(c.query, c.must) {
			t.Errorf("%s 缺 %q：%s", name, c.must, c.query)
		}
	}
}
