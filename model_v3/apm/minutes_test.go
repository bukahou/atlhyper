package apm

import (
	"math"
	"testing"
	"time"
)

func minuteWith(t *testing.T, at int64, errs int64, latencies ...time.Duration) MinuteStats {
	t.Helper()
	counts := map[uint64]uint64{}
	var sum uint64
	for _, d := range latencies {
		counts[MinuteLatencyKey(at, uint64(d))]++
		sum += uint64(d)
	}
	keys, n := []uint64{}, []uint64{}
	for k := uint64(at/60) * minuteKeyStep; k < uint64(at/60+1)*minuteKeyStep; k++ {
		if counts[k] > 0 {
			keys, n = append(keys, k), append(n, counts[k])
		}
	}
	list, err := MinutesFromSums([]uint64{uint64(at / 60)}, []uint64{uint64(errs)}, []uint64{sum}, keys, n)
	if err != nil || len(list) != 1 {
		t.Fatalf("%v %v", list, err)
	}
	return list[0]
}

// 每分钟各自的数：几分钟加起来的请求数、失败数、平均、比某条线慢的个数与分位数，与直接数的一样（分位数差不到一格）
func TestMinutes_SumOfAnyFewMinutes(t *testing.T) {
	ms := func(list ...int) (out []time.Duration) {
		for _, v := range list {
			out = append(out, time.Duration(v)*time.Millisecond)
		}
		return out
	}
	list := []MinuteStats{
		minuteWith(t, 600, 0, ms(10, 10, 12, 20)...),
		minuteWith(t, 660, 2, ms(200, 220, 240, 900)...),
		minuteWith(t, 720, 1, ms(210, 230)...),
	}
	all := SumMinutes(list)
	if all.Count != 10 || all.Errors != 3 || math.Abs(all.MeanMs()-205.2) > 0.01 {
		t.Errorf("三分钟合起来：%d 个、%d 个失败、平均 %.1f", all.Count, all.Errors, all.MeanMs())
	}
	if last := SumMinutes(list[1:]); last.Count != 6 || last.Errors != 3 {
		t.Errorf("后两分钟：%d 个、%d 个失败", last.Count, last.Errors)
	}
	if n := all.SlowerThan(100); math.Abs(n-6) > 0.01 {
		t.Errorf("比 100 毫秒慢的 %.2f 个，应为 6", n)
	}
	if p := all.QuantileMs(1); p < 800 || p > 1000 {
		t.Errorf("最慢的 %.0f，应在 900 上下（差不到一格）", p)
	}
	if empty := SumMinutes(nil); empty.Count != 0 || empty.QuantileMs(0.99) != 0 || empty.MeanMs() != 0 {
		t.Errorf("没有请求：%+v", empty)
	}
}

// 库里读出来的几列对不上时报错，不给出错的数
func TestMinutesFromSums_RejectsMismatched(t *testing.T) {
	if _, err := MinutesFromSums([]uint64{10}, nil, []uint64{5}, nil, nil); err == nil {
		t.Error("各列长短不同应报错")
	}
	if _, err := MinutesFromSums([]uint64{10}, []uint64{0}, []uint64{5}, []uint64{11 * minuteKeyStep}, []uint64{1}); err == nil {
		t.Error("耗时分布里有别的分钟应报错")
	}
}
