package sustained

import (
	"math"
	"math/rand/v2"
	"testing"
	"time"

	"AtlHyper/common/norace"
)

// slowed 在 on 说的时候慢 times 倍
func slowed(ms func(time.Time, *rand.Rand) float64, times float64, on func(time.Time) bool) func(time.Time, *rand.Rand) float64 {
	return func(t time.Time, rng *rand.Rand) float64 {
		if on(t) {
			return ms(t, rng) * times
		}
		return ms(t, rng)
	}
}

func steady(v float64) func(time.Time) float64 { return func(time.Time) float64 { return v } }

// minutesOfDay 每天 hour 点起的 minutes 分钟里
func minutesOfDay(hour, minutes float64) func(time.Time) bool {
	return func(t time.Time) bool { h := hourOfDay(t); return h >= hour && h < hour+minutes/60 }
}

func weekend(t time.Time) bool { return t.Weekday() == time.Saturday || t.Weekday() == time.Sunday }

// mixed 有几成请求走慢得多的那种接口
func mixed(share float64) func(time.Time, *rand.Rand) float64 {
	return func(_ time.Time, rng *rand.Rand) float64 {
		if rng.Float64() < share {
			return 900 * math.Exp(0.5*rng.NormFloat64())
		}
		return 20 * math.Exp(0.6*rng.NormFloat64())
	}
}

// sessions 一个人在用的：用一阵歇一阵，用的时候连着点
func sessions(t time.Time) float64 {
	h := hourOfDay(t)
	if h < 8 || h > 23 {
		return 0
	}
	block := t.Unix() / 1200 // 二十分钟一段，一半以上的段里有人
	if rand.New(rand.NewPCG(uint64(block), 5)).Float64() < 0.4 {
		return 0
	}
	if t.Unix()%180 < 120 {
		return 0.5
	}
	return 0
}

// 平时的各种样子，放三天（工作日到周末各一次），一个都不该报
func TestUsualShapesStayQuiet(t *testing.T) {
	if norace.Rerun(t, "TestUsualShapesStayQuiet") {
		return
	}
	never := func(time.Time) bool { return false }
	shapes := []shape{
		{name: "每秒两百个", rate: day(200, 0.7), ms: lognormal(12, 0.5)},
		{name: "每秒五个，耗时很散", rate: day(5, 0.6), ms: lognormal(60, 1.1)},
		{name: "五秒一个", rate: day(0.2, 0.6), ms: lognormal(80, 0.9)},
		{name: "每分钟一个", rate: steady(1.0 / 60), ms: lognormal(120, 1), fails: steady(0.01)},
		{name: "两种接口混着，慢的占百分之四", rate: day(4, 0.6), ms: mixed(0.04)},
		{name: "两种接口混着，慢的占百分之五", rate: day(1.5, 0.6), ms: mixed(0.05)},
		{name: "每个整点的任务让它慢三倍，十二分钟", rate: day(3, 0.4), ms: slowed(lognormal(40, 0.6), 3, func(t time.Time) bool { return t.Minute() < 12 })},
		{name: "每晚十一点慢三倍，二十分钟", rate: day(3, 0.4), ms: slowed(lognormal(40, 0.6), 3, minutesOfDay(23, 20))},
		{name: "每天三点有十五分钟失败多", rate: day(3, 0.4), ms: lognormal(40, 0.6), fails: func(t time.Time) float64 {
			if minutesOfDay(3, 15)(t) {
				return 0.06
			}
			return 0.002
		}},
		{name: "每天两点的批处理写四百条错误日志", rate: day(3, 0.4), ms: lognormal(40, 0.6), logs: func(t time.Time) float64 {
			if minutesOfDay(2, 10)(t) {
				return 0.7
			}
			return 0.02
		}},
		{name: "工作日才有人用", rate: func(t time.Time) float64 {
			if weekend(t) || hourOfDay(t) < 9 || hourOfDay(t) > 19 {
				return 0
			}
			return 1.5
		}, ms: lognormal(50, 0.7)},
		{name: "一个人在用", rate: sessions, ms: lognormal(90, 1)},
		{name: "平时就有百分之二失败", rate: day(2, 0.5), ms: lognormal(40, 0.6), fails: steady(0.02)},
		{name: "很快的接口", rate: day(30, 0.5), ms: slowed(lognormal(1.5, 0.5), 4, func(t time.Time) bool { return t.Unix()/1500%7 == 3 })},
		{name: "隔一阵抖一分钟", rate: day(4, 0.4), ms: slowed(lognormal(40, 0.6), 10, func(t time.Time) bool { return t.Unix()/60%211 == 7 }), fails: func(t time.Time) float64 {
			if t.Unix()/60%173 == 5 {
				return 0.4
			}
			return 0.001
		}},
		{name: "照旧", rate: day(3, 0.6), ms: slowed(lognormal(40, 0.6), 1, never)},
	}
	for _, s := range shapes {
		t.Run(s.name, func(t *testing.T) {
			t.Parallel()
			for seed := range uint64(4) {
				for _, f := range play(t, s, seed, 6*24*time.Hour) {
					t.Errorf("误报（第 %d 份）：%s 起，%s 报，到 %s；%s", seed, f.Since.Format("01-02 15:04"), f.at.Format("15:04"), f.until.Format("15:04"), f.Detail)
				}
			}
		})
	}
}
