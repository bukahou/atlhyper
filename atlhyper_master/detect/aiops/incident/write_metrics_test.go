package incident

import (
	"context"
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

// collected 内存指标读取器读一次：计数按某个属性值合计、积压年龄（秒，没读到为 -1）
type collected struct {
	sums map[string]map[string]int64 // 指标名 → 属性值 → 合计
	age  float64
}

func collectWriteMetrics(t *testing.T, reader *sdkmetric.ManualReader) collected {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	out := collected{sums: map[string]map[string]int64{}, age: -1}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			switch data := m.Data.(type) {
			case metricdata.Sum[int64]:
				out.sums[m.Name] = map[string]int64{}
				for _, dp := range data.DataPoints {
					for _, key := range []attribute.Key{"reason", "result"} {
						if v, ok := dp.Attributes.Value(key); ok {
							out.sums[m.Name][v.AsString()] += dp.Value
						}
					}
				}
			case metricdata.Gauge[float64]:
				if m.Name == WriteBacklogAgeMetric && len(data.DataPoints) == 1 {
					out.age = data.DataPoints[0].Value
				}
			}
		}
	}
	return out
}

// 积压看得见：堵着时最老一步等了多久；停机时丢掉的步数；重启补写的结果
func TestWriteMetrics_BacklogDropAndReplay(t *testing.T) {
	ctx := context.Background()
	s, r, conn := openSQLiteStoreWithConn(t)
	clock := transitionEpoch.Add(time.Hour)
	s.now = func() time.Time { return clock }
	reader := sdkmetric.NewManualReader()
	s.ExportMetrics(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)).Meter("test"))
	j := openJournal(t)
	s.WithRecurrenceJournal(j)
	recoveredIncident(t, s)

	if got := collectWriteMetrics(t, reader); got.age != 0 {
		t.Fatalf("没有积压时为 0: %v", got.age)
	}
	release := lockStateUpdate(t, conn)
	defer func() { release() }()
	recurOnce(s)
	clock = clock.Add(30 * time.Second)
	if got := collectWriteMetrics(t, reader); got.age != 30 {
		t.Fatalf("最老一步等了 30 秒: %v", got.age)
	}
	if age := s.BacklogAge(); age != 30*time.Second {
		t.Fatalf("BacklogAge: %v", age)
	}

	pending := s.PendingWrites()
	left := s.FlushPendingBeforeExit(ctx)
	got := collectWriteMetrics(t, reader)
	if len(left) != pending || got.sums[WritesDroppedMetric][dropExit] != int64(pending) {
		t.Fatalf("停机时丢掉 %d 步，指标 %v", pending, got.sums[WritesDroppedMetric])
	}
	if got.age != 0 {
		t.Fatalf("丢掉之后没有积压: %v", got.age)
	}

	// 重启：同一个库与日志，锁已放开
	release()
	release = func() {}
	restarted := NewStore(r).WithRecurrenceJournal(j)
	replayReader := sdkmetric.NewManualReader()
	restarted.ExportMetrics(sdkmetric.NewMeterProvider(sdkmetric.WithReader(replayReader)).Meter("test"))
	if _, err := restarted.ReplayRecurrenceJournal(ctx); err != nil {
		t.Fatal(err)
	}
	if got := collectWriteMetrics(t, replayReader); got.sums[RecurrenceReplaysMetric][replayApplied] != 1 {
		t.Fatalf("补写 1 次: %v", got.sums[RecurrenceReplaysMetric])
	}
}
