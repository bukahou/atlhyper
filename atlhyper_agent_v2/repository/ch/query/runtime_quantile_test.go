package query

import (
	"math"
	"testing"
	"time"

	"AtlHyper/model_v3/apm"
)

// 回收停顿按格出 P99：累计型每格取这一格最后一次减上一格最后一次（第一格取格内首尾之差，计数归零时取这一格的最后一次），
// 增量型取这一格的合计；同一格里各 Pod、各序列相加；这一格一次回收都没有时不出点
func TestQuantileSeriesOf(t *testing.T) {
	b := func(i int) time.Time { return rt0.Add(time.Duration(i) * time.Minute) }
	bounds := []float64{0.01, 0.1} // 秒：(0,10ms] (10ms,100ms] (100ms,∞)
	cum := func(at time.Time, pod string, first, last []uint64) runtimeHistBucket {
		return runtimeHistBucket{at: at, pod: pod, key: 1, runtimeHist: runtimeHist{name: "jvm.gc.duration", temporality: 2, first: first, last: last, bounds: bounds}}
	}
	rows := []runtimeHistBucket{
		// p1 累计型：第一格格内 10 → 110（新增 100，都在第一个桶）；第二格新增在第二个桶；第三格没有新的回收；第四格归零重来
		cum(b(0), "p1", []uint64{10, 0, 0}, []uint64{110, 0, 0}),
		cum(b(1), "p1", []uint64{110, 0, 0}, []uint64{110, 100, 0}),
		cum(b(2), "p1", []uint64{110, 100, 0}, []uint64{110, 100, 0}),
		cum(b(3), "p1", []uint64{0, 0, 0}, []uint64{0, 0, 4}),
		// p2 增量型：第一格合计 100 次在第二个桶，与 p1 同一格相加
		{at: b(0), pod: "p2", key: 2, runtimeHist: runtimeHist{name: "jvm.gc.duration", temporality: 1, total: []uint64{0, 100, 0}, bounds: bounds}},
		// 认不出的指标不算
		{at: b(0), pod: "p3", key: 3, runtimeHist: runtimeHist{name: "something.else", temporality: 1, total: []uint64{0, 0, 9}, bounds: bounds}},
	}
	got := quantileSeriesOf(rows, apm.RuntimeGCPause)
	if got.Metric != apm.RuntimeGCPause || len(got.Points) != 3 {
		t.Fatalf("三格有回收（第三格没有，不出点）：%+v", got)
	}
	want := []struct {
		at time.Time
		ms float64
	}{
		{b(0), 98.2}, // 200 次：前 100 在 (0,10ms]、后 100 在 (10,100ms]，P99 落在第二个桶的 98%
		{b(1), 99.1}, // 只有第二个桶的 100 次
		{b(3), 100},  // 归零后只看这一格最后一次：都在没有上界的桶，取下界 100ms
	}
	for i, w := range want {
		p := got.Points[i]
		if !p.At.Equal(w.at) || math.Abs(p.Value-w.ms) > 1e-6 {
			t.Errorf("第 %d 点：%v %.3f，want %v %.3f", i, p.At, p.Value, w.at, w.ms)
		}
	}
}

// 行数到了上限：按格从新到旧，最早那一格可能不全，整格去掉
func TestTrimTruncatedHistBuckets(t *testing.T) {
	b := func(i int) time.Time { return rt0.Add(time.Duration(i) * time.Minute) }
	newestFirst := []runtimeHistBucket{{at: b(3)}, {at: b(2)}, {at: b(2)}, {at: b(1)}, {at: b(1)}}
	kept, truncated := trimTruncatedHistBuckets(newestFirst, 4)
	if !truncated || len(kept) != 3 || !kept[len(kept)-1].at.Equal(b(2)) {
		t.Fatalf("截掉不全的最早一格：%v %+v", truncated, kept)
	}
	if kept, truncated := trimTruncatedHistBuckets(newestFirst[:2], 4); truncated || len(kept) != 2 {
		t.Errorf("没到上限不截：%v %d", truncated, len(kept))
	}
}

// 两处各自截了：所有曲线都完整的起点取较晚的
func TestLaterOf(t *testing.T) {
	a, b := rt0, rt0.Add(time.Hour)
	if got := laterOf(&a, &b); !got.Equal(b) {
		t.Errorf("取较晚的：%v", got)
	}
	if got := laterOf(nil, &a); !got.Equal(a) {
		t.Errorf("一处没截：%v", got)
	}
	if got := laterOf(nil, nil); got != nil {
		t.Errorf("都没截：%v", got)
	}
}
