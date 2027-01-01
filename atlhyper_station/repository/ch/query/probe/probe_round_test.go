package probe

import (
	"context"
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"AtlHyper/common/metricnames"
)

func TestSameProbeRound(t *testing.T) {
	base := time.Date(2026, 12, 1, 14, 23, 0, 123456789, time.UTC)
	cases := []struct {
		name string
		d    time.Duration
		want bool
	}{
		{"同一时刻", 0, true},
		{"同一轮，后几微秒", 3 * time.Microsecond, true},
		{"同一轮，前几微秒", -3 * time.Microsecond, true},
		{"超过上限", 1500 * time.Millisecond, false},
		{"下一轮", 30 * time.Second, false},
		{"上一轮", -30 * time.Second, false},
	}
	for _, c := range cases {
		if got := sameProbeRound(base.Add(c.d), base); got != c.want {
			t.Errorf("%s：得到 %v，应为 %v", c.name, got, c.want)
		}
	}
}

// 与探测导出同样的做法（手动收集、增量）：同一次收集里的状态与耗时两个指标，时间戳要能认作同一轮
func TestSameProbeRound_SDKCollect(t *testing.T) {
	ctx := context.Background()
	delta := func(sdkmetric.InstrumentKind) metricdata.Temporality { return metricdata.DeltaTemporality }
	reader := sdkmetric.NewManualReader(sdkmetric.WithTemporalitySelector(delta))
	meter := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)).Meter("test")
	duration, err := meter.Float64Gauge(metricnames.ProbeMetricDuration)
	if err != nil {
		t.Fatal(err)
	}
	status, err := meter.Int64Gauge(metricnames.ProbeMetricStatus)
	if err != nil {
		t.Fatal(err)
	}
	host := metric.WithAttributes(attribute.String(metricnames.ProbeAttrHost, "example.com"))
	duration.Record(ctx, 120, host)
	status.Record(ctx, 1, host)

	var rm metricdata.ResourceMetrics
	if err := reader.Collect(ctx, &rm); err != nil {
		t.Fatal(err)
	}
	times := map[string]time.Time{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			switch d := m.Data.(type) {
			case metricdata.Gauge[float64]:
				times[m.Name] = d.DataPoints[0].Time
			case metricdata.Gauge[int64]:
				times[m.Name] = d.DataPoints[0].Time
			}
		}
	}
	dt, st := times[metricnames.ProbeMetricDuration], times[metricnames.ProbeMetricStatus]
	if dt.IsZero() || st.IsZero() {
		t.Fatalf("没收集到两个指标：%v", times)
	}
	if !sameProbeRound(dt, st) {
		t.Errorf("同一次收集的两个指标没认作同一轮：耗时 %s，状态 %s", dt.Format(time.RFC3339Nano), st.Format(time.RFC3339Nano))
	}
}
