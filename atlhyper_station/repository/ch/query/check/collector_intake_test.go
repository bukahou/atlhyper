package check

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_station/repository/ch/query/querytest"
	"AtlHyper/model/cluster"
)

var intakeNow = time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)

func minutesAgo(n int) time.Time { return intakeNow.Add(-time.Duration(n) * time.Minute) }

func intakeOf(t *testing.T, counters, queues [][]any) *cluster.TelemetryIntake {
	t.Helper()
	repo := &collectorIntakeRepository{client: &querytest.CannedRows{ByText: map[string][][]any{"otel_metrics_sum": counters, "otel_metrics_gauge": queues}}, now: func() time.Time { return intakeNow }}
	got, err := repo.RecentTelemetryIntake(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func series(metric string, points ...any) []any {
	var at []int64
	var values []float64
	for i := 0; i < len(points); i += 2 {
		at, values = append(at, minutesAgo(points[i].(int)).Unix()), append(values, points[i+1].(float64))
	}
	return []any{metric, at, values}
}

// 累计值换成这一天里涨了多少：一天以前就在涨的只算这一天的；这一天里才出现的从 0 算起；采集器重启后从 0 重新数。几条序列相加
func TestTelemetryIntake_Counts(t *testing.T) {
	queue := [][]any{{"clickhouse", "traces", 1000.0, 512000.0, minutesAgo(1)}, {"clickhouse/metrics", "metrics", 1331200.0, 2048000.0, minutesAgo(1)}}
	got := intakeOf(t, [][]any{
		series("otelcol_exporter_send_failed_spans", 1440, 100.0, 600, 100.0, 599, 612.0, 598, 612.0),
		series("otelcol_exporter_send_failed_metric_points", 300, 8000.0, 299, 9000.0, 200, 500.0),
		series("otelcol_receiver_refused_log_records", 1439, 7.0, 10, 7.0), // 这一天里没有涨
		series("otelcol_receiver_refused_spans", 90, 50.0),
		series("otelcol_receiver_refused_spans", 80, 30.0, 70, 40.0),
	}, queue)
	want := &cluster.TelemetryIntake{
		Lost: []cluster.IntakeLoss{
			{Signal: "traces", Items: 512, FirstAt: minutesAgo(599), LastAt: minutesAgo(599)},
			{Signal: "metrics", Items: 9500, FirstAt: minutesAgo(300), LastAt: minutesAgo(200)},
		},
		Refused:  []cluster.IntakeLoss{{Signal: "traces", Items: 90, FirstAt: minutesAgo(90), LastAt: minutesAgo(70)}},
		QueuePct: 65, QueueAt: minutesAgo(1),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("得到 %+v\n要   %+v", got, want)
	}
}

// 一条都没有丢、只有队列的读数：两张名单是空的，不是没有；什么都没有（旧的采集器配置）才是 nil
func TestTelemetryIntake_NothingLost(t *testing.T) {
	got := intakeOf(t, nil, [][]any{{"clickhouse", "logs", 0.0, 512000.0, minutesAgo(1)}})
	if got == nil || got.Lost == nil || got.Refused == nil || len(got.Lost)+len(got.Refused) != 0 {
		t.Errorf("得到 %+v", got)
	}
	if got := intakeOf(t, nil, nil); got != nil {
		t.Errorf("没有抓采集器自己：%+v", got)
	}
}

// 一分钟查一次就够：它一分钟才抓一次。查询只看一天，按排序键只读这几个指标
func TestTelemetryIntake_CachedAndBounded(t *testing.T) {
	client := &querytest.CannedRows{ByText: map[string][][]any{"otel_metrics_gauge": {{"clickhouse", "logs", 0.0, 512000.0, minutesAgo(1)}}}}
	now := intakeNow
	repo := &collectorIntakeRepository{client: client, now: func() time.Time { return now }}
	for range 5 {
		if _, err := repo.RecentTelemetryIntake(context.Background()); err != nil {
			t.Fatal(err)
		}
		now = now.Add(10 * time.Second)
	}
	if len(client.Queries) != 2 {
		t.Errorf("50 秒里查了 %d 次", len(client.Queries))
	}
	for _, q := range client.Queries {
		for _, must := range []string{"ServiceName = ''", "MetricName IN (", "INTERVAL", "LIMIT "} {
			if !strings.Contains(q, must) {
				t.Errorf("缺 %q：%s", must, q)
			}
		}
	}
}
