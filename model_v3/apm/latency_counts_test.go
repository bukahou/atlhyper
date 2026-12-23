package apm

import (
	"errors"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
)

// encode 一批耗时编码成一份分布（测试用：格号与个数由 ClickHouse 算，这里照同一个算法在 Go 里算）
func encode(t testing.TB, durations []uint64) (encoded []byte, lo, hi uint64) {
	t.Helper()
	counts := map[uint16]uint64{}
	for _, d := range durations {
		counts[LatencyBucketOf(d)]++
	}
	var buckets []uint16
	for b := range counts {
		buckets = append(buckets, b)
	}
	slices.Sort(buckets)
	ns := make([]uint64, len(buckets))
	for i, b := range buckets {
		ns[i] = counts[b]
	}
	encoded, err := EncodeLatencyCounts(buckets, ns)
	if err != nil {
		t.Fatal(err)
	}
	return encoded, slices.Min(durations), slices.Max(durations)
}

func exactMs(sorted []uint64, q float64) float64 {
	rank := q * float64(len(sorted)-1)
	i := int(rank)
	v := float64(sorted[i])
	if i+1 < len(sorted) {
		v += (float64(sorted[i+1]) - v) * (rank - float64(i))
	}
	return v / 1e6
}

// sampledMs ClickHouse 的 quantile 的做法：最多留 8192 个样本，从样本里取
func sampledMs(durations []uint64, q float64, rng *rand.Rand) float64 {
	const size = 8192
	kept := slices.Clone(durations[:min(size, len(durations))])
	for i := size; i < len(durations); i++ {
		if j := rng.IntN(i + 1); j < size {
			kept[j] = durations[i]
		}
	}
	slices.Sort(kept)
	return exactMs(kept, q)
}

func offPct(got, want float64) float64 { return math.Abs(got-want) / want * 100 }

// 合出来的分位数与逐个排序取的差多少：7 天、每小时一份、逐小时相加。几种形状都不超过一格（2.2%），
// 且不比 ClickHouse 现在的做法（抽 8192 个样本）差多少
func TestLatencyCounts_MergedQuantiles(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	lognormal := func(medianMs, sigma float64) func() float64 {
		return func() float64 { return medianMs * math.Exp(sigma*rng.NormFloat64()) }
	}
	fast, slow := lognormal(3, 0.6), lognormal(400, 0.8)
	for _, shape := range []struct {
		name string
		n    int
		ms   func() float64
	}{
		{"对数正态", 1_000_000, lognormal(20, 1)},
		{"长尾", 1_000_000, func() float64 { return 5 / math.Pow(1-rng.Float64(), 1/1.2) }},
		{"两种请求混着", 1_000_000, func() float64 {
			if rng.Float64() < 0.06 {
				return slow()
			}
			return fast()
		}},
		{"有超时封顶", 300_000, func() float64 { return min(slow(), 5000) }},
		{"请求很少", 200, lognormal(20, 1)},
	} {
		all := make([]uint64, shape.n)
		for i := range all {
			all[i] = uint64(shape.ms() * 1e6)
		}
		var merged LatencyCounts
		for hour := range 168 {
			if part := all[hour*len(all)/168 : (hour+1)*len(all)/168]; len(part) > 0 {
				if err := merged.Add(encode(t, part)); err != nil {
					t.Fatal(err)
				}
			}
		}
		sorted := slices.Clone(all)
		slices.Sort(sorted)
		for _, q := range []float64{0.5, 0.95, 0.99} {
			want, got := exactMs(sorted, q), merged.QuantileMs(q)
			sampled := 0.0
			for range 20 {
				sampled = max(sampled, offPct(sampledMs(all, q, rng), want))
			}
			t.Logf("%s P%g：准确 %.3f，合出来 %.3f（差 %.2f%%），抽样 20 次最多差 %.2f%%", shape.name, q*100, want, got, offPct(got, want), sampled)
			limit := 2.2
			if shape.n < 1000 {
				limit = 5 // 请求很少时相邻两个请求之间隔着好几格，差在取哪一个
			}
			if offPct(got, want) > limit {
				t.Errorf("%s P%g：合出来 %.3f，准确 %.3f，差 %.2f%%", shape.name, q*100, got, want, offPct(got, want))
			}
		}
	}
}

// 分几份加与一次加完逐字相同；只有一个请求时就是它的耗时；一个都没有时为 0
func TestLatencyCounts_Add(t *testing.T) {
	durations := []uint64{500, 1_000, 1_022, 5_000_000, 5_000_001, 80_000_000, 3_600_000_000_000}
	var whole, parts, one, none LatencyCounts
	if err := whole.Add(encode(t, durations)); err != nil {
		t.Fatal(err)
	}
	for _, d := range durations {
		if err := parts.Add(encode(t, []uint64{d})); err != nil {
			t.Fatal(err)
		}
	}
	for q := 0.0; q <= 1; q += 0.05 {
		if a, b := whole.QuantileMs(q), parts.QuantileMs(q); a != b {
			t.Errorf("P%g：一次加完 %v，分几份加 %v", q*100, a, b)
		}
	}
	if err := one.Add(encode(t, []uint64{50_000_000})); err != nil {
		t.Fatal(err)
	}
	if got := one.QuantileMs(0.95); got != 50 {
		t.Errorf("只有一个 50 毫秒的请求：%v", got)
	}
	if got := none.QuantileMs(0.95); got != 0 {
		t.Errorf("没有请求：%v", got)
	}
}

// 损坏的编码报错，不当成没有请求
func TestLatencyCounts_Broken(t *testing.T) {
	var c LatencyCounts
	for name, b := range map[string][]byte{"截断": {0x80}, "少一个数": {1}, "格号太大": {0xff, 0xff, 0x7f, 1}} {
		if err := c.Add(b, 1, 1); !errors.Is(err, ErrLatencyCounts) {
			t.Errorf("%s：%v", name, err)
		}
	}
	if _, err := EncodeLatencyCounts([]uint16{3, 2}, []uint64{1, 1}); !errors.Is(err, ErrLatencyCounts) {
		t.Errorf("格号倒着排：%v", err)
	}
	if _, err := EncodeLatencyCounts([]uint16{3}, nil); !errors.Is(err, ErrLatencyCounts) {
		t.Errorf("个数对不上：%v", err)
	}
}

// 比某个值慢的有几个：与一个个数出来的相差不超过一格
func TestLatencyCounts_CountAbove(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	all := make([]uint64, 50_000)
	for i := range all {
		all[i] = uint64(40e6 * math.Exp(0.7*rng.NormFloat64()))
	}
	var c LatencyCounts
	if err := c.Add(encode(t, all)); err != nil {
		t.Fatal(err)
	}
	for _, ms := range []float64{0, 5, 40, 90, 200, 100_000} {
		low, high := 0, 0
		for _, d := range all {
			if float64(d) > ms*1e6*1.023 {
				low++
			}
			if float64(d) > ms*1e6/1.023 {
				high++
			}
		}
		if got := c.CountAbove(ms); got < float64(low)-0.001 || got > float64(high)+0.001 {
			t.Errorf("比 %v 毫秒慢的 %v 个，应在 %d–%d 之间", ms, got, low, high)
		}
	}
	if c.Total() != 50_000 {
		t.Errorf("一共 %d 个", c.Total())
	}
}
