package query

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_station/repository/ch/query/querytest"
	"AtlHyper/atlhyper_station/sdk"
	"AtlHyper/common/metricnames"
	"AtlHyper/model/metrics"
)

// 累计值：同一次运行里最大减最小，几次运行相加；只有一个点的说不出过了多久，不要
func TestThrottlingQuery(t *testing.T) {
	q := throttlingQuery("TimeUnix >= ?")
	for _, must := range []string{"FROM otel_metrics_sum", "ServiceName = ''", "Attributes['" + metricnames.KubeletAttrContainerID + "']", "samples > 1", "LIMIT ", "TimeUnix >= ?",
		"maxIf(Value, MetricName = '" + metricnames.KubeletThrottlePeriods + "') - minIf(Value, MetricName = '" + metricnames.KubeletThrottlePeriods + "')",
		"maxIf(Value, MetricName = '" + metricnames.KubeletThrottledPeriods + "') - minIf(Value, MetricName = '" + metricnames.KubeletThrottledPeriods + "')",
		"maxIf(Value, MetricName = '" + metricnames.KubeletThrottledTime + "') - minIf(Value, MetricName = '" + metricnames.KubeletThrottledTime + "')"} {
		if !strings.Contains(q, must) {
			t.Errorf("缺 %q：\n%s", must, q)
		}
	}
}

// CPU 曲线带上各容器被限流的情况，同一段时间、同一批 Pod；内存曲线不查。没查到时曲线照给、说是没查到
func TestPodSeries_CarriesThrottling(t *testing.T) {
	curve := [][]any{{podT0, 0.4, 0.5, uint32(1), podT0.Add(30 * time.Second)}}
	throttled := [][]any{{"shop", "checkout-1", "app", 600.0, 150.0, 12.5}}
	client := &querytest.CannedRows{ByText: map[string][][]any{"otel_metrics_gauge": curve, "otel_metrics_sum": throttled}}
	repo := NewPodSeriesQueryRepository(client)
	got, err := repo.PodSeries(context.Background(), "shop", "checkout-1", metrics.PodMetricCPU, podT0, podT0.Add(time.Hour), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	want := []metrics.ContainerThrottling{{Namespace: "shop", Pod: "checkout-1", Container: "app", Periods: 600, ThrottledPeriods: 150, ThrottledSeconds: 12.5}}
	if !reflect.DeepEqual(got.Throttling, want) || got.ThrottlingFailed || len(got.Points) != 1 {
		t.Errorf("得到 %+v", got)
	}
	if args := client.Args[1]; !reflect.DeepEqual(args, []any{"shop", podT0, podT0.Add(time.Hour), "checkout-1"}) {
		t.Errorf("要是同一段时间、同一个 Pod：%v", args)
	}

	client = &querytest.CannedRows{ByText: map[string][][]any{"otel_metrics_gauge": curve}}
	got, _ = NewPodSeriesQueryRepository(client).PodSeries(context.Background(), "shop", "checkout-1", metrics.PodMetricCPU, podT0, podT0.Add(time.Hour), time.Minute)
	if got.Throttling == nil || len(got.Throttling) != 0 {
		t.Errorf("查了、一个都没有，要是空数组：%+v", got.Throttling)
	}
	client = &querytest.CannedRows{ByText: map[string][][]any{"otel_metrics_gauge": curve}}
	got, _ = NewPodSeriesQueryRepository(client).PodSeries(context.Background(), "shop", "checkout-1", metrics.PodMetricMemory, podT0, podT0.Add(time.Hour), time.Minute)
	if got.Throttling != nil || len(client.Queries) != 1 {
		t.Errorf("内存曲线不该查限流：%d 条查询，%+v", len(client.Queries), got.Throttling)
	}

	broken := &failsOn{CannedRows: querytest.CannedRows{ByText: map[string][][]any{"otel_metrics_gauge": curve}}, text: "otel_metrics_sum"}
	got, err = NewPodSeriesQueryRepository(broken).PodSeries(context.Background(), "shop", "checkout-1", metrics.PodMetricCPU, podT0, podT0.Add(time.Hour), time.Minute)
	if err != nil || len(got.Points) != 1 || got.Throttling != nil || !got.ThrottlingFailed {
		t.Errorf("限流没查到，曲线要照给：%+v %v", got, err)
	}
}

// 容量的实际用量带上最近一天的限流，按命名空间、Pod、容器对上；没查到时用量照给
func TestCapacityUsage_CarriesThrottling(t *testing.T) {
	usage := func(pod, container string) []any {
		return []any{"shop", pod, container, 0.4, 0.5, 100.0, 120.0, podT0, podT0.Add(time.Hour), []uint64{1}, []uint64{1}}
	}
	rows := map[string][][]any{"otel_metrics_gauge": {usage("checkout-1", "app"), usage("checkout-1", "proxy")},
		"otel_metrics_sum": {{"shop", "checkout-1", "app", 600.0, 150.0, 12.5}, {"shop", "gone", "app", 1.0, 1.0, 1.0}}}
	client := &querytest.CannedRows{ByText: rows}
	got, err := NewCapacityQueryRepository(client, nil).CapacityUsage(context.Background(), 7*24*time.Hour)
	if err != nil || len(got) != 2 {
		t.Fatalf("%v %+v", err, got)
	}
	if got[0].Throttling == nil || got[0].Throttling.ThrottledPeriods != 150 || got[1].Throttling != nil {
		t.Errorf("app 有、proxy 没有上限所以没有：%+v %+v", got[0].Throttling, got[1].Throttling)
	}
	if args := client.Args[1]; !reflect.DeepEqual(args, []any{int64(24 * 3600)}) {
		t.Errorf("限流只看最近一天：%v", args)
	}
	broken := &failsOn{CannedRows: querytest.CannedRows{ByText: rows}, text: "otel_metrics_sum"}
	if got, err := NewCapacityQueryRepository(broken, nil).CapacityUsage(context.Background(), 7*24*time.Hour); err != nil || len(got) != 2 {
		t.Errorf("限流没查到，用量要照给：%v %+v", err, got)
	}
}

// failsOn 带着这段文字的查询失败，别的照 querytest.CannedRows
type failsOn struct {
	querytest.CannedRows
	text string
}

func (f *failsOn) Query(ctx context.Context, q string, args ...any) (sdk.Rows, error) {
	if strings.Contains(q, f.text) {
		return nil, errors.New("连不上")
	}
	return f.CannedRows.Query(ctx, q, args...)
}
