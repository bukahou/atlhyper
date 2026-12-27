package sustained

import (
	"math"
	"testing"

	"AtlHyper/model_v3/apm"
)

// 坏了几成从坏的那一刻起算：半好半坏的头一分钟、没坏的那几分钟都不算进去；请求太少的、早就全是坏的、已经好了的照原来的数
func TestFailingShare(t *testing.T) {
	good := []int64{0, 0, 0, 0, 0, 0, 0, 0, 0, 0} // 第 0–9 分钟都好着
	for _, c := range []struct {
		name   string
		n      int64 // 一分钟几个请求
		failed []int64
		upTo   float64
		look   Look
		want   float64
		say    bool
	}{
		{name: "第 10 分钟的中间坏起，坏了六成", n: 180, failed: []int64{40, 110, 106, 108}, upTo: 14, look: Look{From: minuteAt(10), Going: true}, want: 0.6, say: true},
		{name: "才坏了一分钟：后面还没有别的，算上这一分钟", n: 180, failed: []int64{45}, upTo: 11, look: Look{From: minuteAt(10), Going: true}, want: 0.25, say: true},
		{name: "坏了以后一共才几个请求，说不出几成", n: 6, failed: []int64{4, 5, 3}, upTo: 13, look: Look{From: minuteAt(10), Going: true}},
		{name: "坏了很久，最近几分钟早就全是坏的", n: 180, failed: []int64{110, 108, 106, 108, 108, 108, 108, 108}, upTo: 18, look: Look{From: minuteAt(10), Going: true}},
		{name: "已经好了", n: 180, failed: []int64{110, 108, 0, 0}, upTo: 14, look: Look{From: minuteAt(10), To: minuteAt(12)}},
	} {
		t.Run(c.name, func(t *testing.T) {
			now, tr := minuteAt(c.upTo), &track{}
			tr.minutes.take(perMinute(0, c.n, append(good[:10:10], c.failed...)...), now, 0, minuteCover{}, nil)
			n := 0.0
			for _, m := range tr.minutes.since(now.Add(-apm.SnapshotWindow)) {
				n += float64(m.Count)
			}
			tr.ring = ring{{at: now, n: n}}
			got, ok := tr.failingShare(c.look, now)
			if ok != c.say || math.Abs(got-c.want) > 0.01 {
				t.Errorf("%.2f %v，应为 %.2f %v", got, ok, c.want, c.say)
			}
		})
	}
}
