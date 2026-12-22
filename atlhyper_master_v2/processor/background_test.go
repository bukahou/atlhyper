package processor

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"AtlHyper/atlhyper_master_v2/datahub/memory"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// slowRig 回调能卡住的 Processor：每次回调先报 entered，等 release 放一次
type slowRig struct {
	*orderRig
	entered chan int // 正在处理第几份
	release chan struct{}
	reader  *metric.ManualReader
}

func newSlowRig() *slowRig {
	r := &slowRig{orderRig: newOrderRig(), entered: make(chan int, 16), release: make(chan struct{}, 16), reader: metric.NewManualReader()}
	r.store = memory.NewMemoryStore(time.Hour, time.Minute, time.Hour)
	r.proc = NewProcessor(Config{Store: r.store, Enricher: r, Now: func() time.Time { return r.clock },
		Meter: metric.NewMeterProvider(metric.WithReader(r.reader)).Meter("test"),
		OnSnapshotReceived: func(clusterID string) {
			s, _ := r.store.GetSnapshot(clusterID)
			r.entered <- int(s.SnapshotSeq)
			<-r.release
			r.mu.Lock()
			defer r.mu.Unlock()
			r.received = append(r.received, fmt.Sprintf("%s:%d", clusterID, s.SnapshotSeq))
		}})
	return r
}

// accept 送一份，返回时应已收下；limit 之内没返回算等住了
func (r *slowRig) accept(t *testing.T, s *cluster.ClusterSnapshot) {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- r.proc.ProcessSnapshot(context.Background(), s.ClusterID, s) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("第 %d 份等着前面的处理完", s.SnapshotSeq)
	}
}

// count 一项指标的数：计数器取和，时长取记了几次
func (r *slowRig) count(t *testing.T, name string) (n int64) {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := r.reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != name {
				continue
			}
			switch d := m.Data.(type) {
			case metricdata.Sum[int64]:
				for _, p := range d.DataPoints {
					n += p.Value
				}
			case metricdata.Histogram[float64]:
				for _, p := range d.DataPoints {
					n += int64(p.Count)
				}
			}
		}
	}
	return n
}

// 处理第 1 份时卡住，又到了 2、3、4：都马上收下，放开之后只处理最新的第 4 份，中间两份记数；
// 中间的仍经补全一遍（Agent 只带一次的内容不丢），但不进 DataHub；与上一份是不是同一批请求按处理过的第 1 份比
func TestBackground_KeepsOnlyLatestWhileBusy(t *testing.T) {
	r := newSlowRig()
	base := orderBase.UnixNano()
	snap := func(seq uint64, latest int64, errors int64) *cluster.ClusterSnapshot {
		s := orderSnap("cluster-a", "run-1", seq, int(seq))
		s.OTel.APMServices = []apm.APMService{{Namespace: "shop", Name: "checkout", LatestSpanUnixNano: latest, SpanCount: 10, ErrorCount: errors}}
		return s
	}
	r.accept(t, snap(1, base, 1))
	if got := <-r.entered; got != 1 {
		t.Fatalf("先处理第 1 份：%d", got)
	}
	r.accept(t, snap(2, base+1, 3)) // 第 2 份带来新的失败
	r.accept(t, snap(3, base+1, 3))
	r.accept(t, snap(4, base+1, 3)) // 之后没有新请求
	if s, _ := r.store.GetSnapshot("cluster-a"); s.SnapshotSeq != 1 {
		t.Fatalf("处理完之前存储里是第 1 份：%d", s.SnapshotSeq)
	}
	r.release <- struct{}{}
	if got := <-r.entered; got != 4 {
		t.Fatalf("接着处理最新的：%d", got)
	}
	r.release <- struct{}{}
	r.proc.WaitIdle()

	if want := []string{"cluster-a:1", "cluster-a:4"}; !slices.Equal(r.received, want) {
		t.Errorf("处理了 %v，应为 %v", r.received, want)
	}
	if want := []string{"cluster-a:1", "cluster-a:2", "cluster-a:3", "cluster-a:4"}; !slices.Equal(r.enriched, want) {
		t.Errorf("补全 %v，应为 %v", r.enriched, want)
	}
	if got := r.timelineSecs("cluster-a"); !slices.Equal(got, []int{1, 4}) {
		t.Errorf("中间的不进 DataHub：%v", got)
	}
	s, _ := r.store.GetSnapshot("cluster-a")
	if row := s.OTel.APMServices[0]; row.Repeated || !row.NewErrors {
		t.Errorf("与处理过的第 1 份比，第 4 份有新请求、新失败：%+v", row)
	}
	if skipped, handled := r.count(t, SnapshotsSupersededMetric), r.count(t, SnapshotDurationMetric); skipped != 2 || handled != 2 {
		t.Errorf("没处理的记 %d 份、处理了 %d 份，应各为 2", skipped, handled)
	}
}

// 收不收按最近收下的那份判（排着的也算）：重复送到的、更早采集的不把排着的换掉
func TestBackground_AdmissionSeesPending(t *testing.T) {
	r := newSlowRig()
	r.accept(t, orderSnap("cluster-a", "run-1", 1, 1))
	<-r.entered
	r.accept(t, orderSnap("cluster-a", "run-1", 5, 5))
	r.accept(t, orderSnap("cluster-a", "run-1", 5, 5))  // 重复
	r.accept(t, orderSnap("cluster-a", "run-1", 3, 3))  // 更早
	r.accept(t, orderSnap("cluster-a", "run-2", 9, 50)) // 另一个进程，正在收的还在报
	r.release <- struct{}{}
	if got := <-r.entered; got != 5 {
		t.Errorf("接着处理第 5 份：%d", got)
	}
	r.release <- struct{}{}
	r.proc.WaitIdle()
	if n := r.count(t, SnapshotsSupersededMetric); n != 0 {
		t.Errorf("不收的不算换掉：%d", n)
	}
}

// 停机：正在处理的与排着的都处理完才返回，之后不再收
func TestBackground_StopFinishesAccepted(t *testing.T) {
	r := newSlowRig()
	r.accept(t, orderSnap("cluster-a", "run-1", 1, 1))
	<-r.entered
	r.accept(t, orderSnap("cluster-a", "run-1", 2, 2))
	stopped := make(chan struct{})
	go func() { defer close(stopped); r.proc.Stop() }()
	select {
	case <-stopped:
		t.Fatal("还没处理完就停了")
	case <-time.After(50 * time.Millisecond):
	}
	r.release <- struct{}{}
	<-r.entered
	r.release <- struct{}{}
	<-stopped
	if want := []string{"cluster-a:1", "cluster-a:2"}; !slices.Equal(r.received, want) {
		t.Errorf("处理了 %v，应为 %v", r.received, want)
	}
	if err := r.proc.ProcessSnapshot(context.Background(), "cluster-a", orderSnap("cluster-a", "run-1", 3, 3)); err == nil {
		t.Error("停了之后不再收")
	}
}

// 处理时崩了一次：只丢这一份，主控不退出，后面的照常处理
func TestBackground_PanicLosesOnlyThatSnapshot(t *testing.T) {
	store := memory.NewMemoryStore(time.Hour, time.Minute, time.Hour)
	var mu sync.Mutex
	var handled []uint64
	proc := NewProcessor(Config{Store: store, OnSnapshotReceived: func(clusterID string) {
		s, _ := store.GetSnapshot(clusterID)
		if s.SnapshotSeq == 1 {
			panic("检测的一步崩了")
		}
		mu.Lock()
		defer mu.Unlock()
		handled = append(handled, s.SnapshotSeq)
	}})
	for seq := range uint64(3) {
		if err := proc.ProcessSnapshot(context.Background(), "cluster-a", orderSnap("cluster-a", "run-1", seq+1, int(seq))); err != nil {
			t.Fatal(err)
		}
		proc.WaitIdle()
	}
	if !slices.Equal(handled, []uint64{2, 3}) {
		t.Errorf("处理了 %v", handled)
	}
}
