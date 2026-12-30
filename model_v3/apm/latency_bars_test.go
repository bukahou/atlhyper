package apm

import (
	"math"
	"slices"
	"testing"
)

func countsOf(t *testing.T, ms ...float64) *LatencyCounts {
	t.Helper()
	c := &LatencyCounts{}
	for _, v := range ms {
		ns := uint64(v * 1e6)
		one, err := EncodeLatencyCounts([]uint16{LatencyBucketOf(ns)}, []uint64{1})
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Add(one, ns, ns); err != nil {
			t.Fatal(err)
		}
	}
	return c
}

func repeated(ms float64, n int) []float64 { return slices.Repeat([]float64{ms}, n) }

func TestBars_EveryRequestInExactlyOneBar(t *testing.T) {
	c := countsOf(t, slices.Concat(repeated(10, 40), repeated(20, 30), repeated(35, 20), repeated(80, 6), []float64{400, 900, 1500, 5002})...)
	bars := c.Bars(14, 0.95)
	if len(bars) < 8 || len(bars) > 14 {
		t.Fatalf("柱子 %d 根", len(bars))
	}
	var sum, slow uint64
	for i, b := range bars {
		sum += b.Count
		if b.Slow {
			slow += b.Count
		}
		if i > 0 && math.Abs(b.FromMs-bars[i-1].ToMs) > 1e-9 {
			t.Errorf("第 %d 根与前一根没有接上：%v / %v", i, b.FromMs, bars[i-1].ToMs)
		}
		if i > 0 && bars[i-1].Slow && !b.Slow {
			t.Errorf("慢的后面又有不慢的：第 %d 根", i)
		}
	}
	if sum != 100 {
		t.Errorf("柱子里一共 %d 个，应是 100", sum)
	}
	if slow < 5 || slow > 10 { // P95 落在 80 毫秒那一格：那一格 6 个加上更慢的 4 个
		t.Errorf("标成慢的 %d 个", slow)
	}
	if first := bars[0]; first.FromMs > 10 || first.Count == 0 {
		t.Errorf("第一根从 %v 开始、%d 个：最快的那些要在里面", first.FromMs, first.Count)
	}
	if last := bars[len(bars)-1]; last.ToMs < 5002 || last.Count == 0 {
		t.Errorf("最后一根到 %v、%d 个：最慢的那个要在里面", last.ToMs, last.Count)
	}
}

func TestBars_AllTheSameSpeed(t *testing.T) {
	bars := countsOf(t, repeated(12, 50)...).Bars(14, 0.95)
	if len(bars) != 1 || bars[0].Count != 50 || bars[0].Slow {
		t.Fatalf("全都一样快时一根、不标慢：%+v", bars)
	}
	if (&LatencyCounts{}).Bars(14, 0.95) != nil {
		t.Error("没有请求时没有柱子")
	}
}

func TestSlowestFrom_NeverMissesOne(t *testing.T) {
	ms := []float64{5, 6, 7, 300, 310, 320, 900, 5002}
	c := countsOf(t, ms...)
	for n := 1; n <= len(ms); n++ {
		from := c.SlowestFromMs(uint64(n))
		got := 0
		for _, v := range ms {
			if v >= from {
				got++
			}
		}
		if got < n {
			t.Errorf("要 %d 个最慢的，从 %v 起只有 %d 个", n, from, got)
		}
	}
	if from := c.SlowestFromMs(1); from < 4500 {
		t.Errorf("只要最慢的一个，却从 %v 起：读得太多", from)
	}
	if from := c.SlowestFromMs(100); from != 0 {
		t.Errorf("一共不到这么多时不设下限，得到 %v", from)
	}
}
