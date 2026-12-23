package sustained

import (
	"math"
	"math/rand/v2"
	"testing"
	"time"

	"AtlHyper/common/norace"
)

// 各种请求量下的变差：两个小时时开始，看报不报、多久报、好了之后多久不再报
func TestWorseShapesAreFound(t *testing.T) {
	if norace.Rerun(t, "TestWorseShapesAreFound") {
		return
	}
	begin := simEpoch.Add(simStart)
	broke, healed := begin.Add(2*time.Hour+7*time.Minute), begin.Add(4*time.Hour)
	bad := func(t time.Time) bool { return !t.Before(broke) && t.Before(healed) }
	rises := func(over time.Duration, from, to float64) func(time.Time) float64 {
		return func(t time.Time) float64 {
			if !bad(t) {
				return from
			}
			return from + (to-from)*min(t.Sub(broke).Seconds()/over.Seconds(), 1)
		}
	}
	drops := func(usual func(time.Time) float64, left float64) func(time.Time) float64 {
		return func(t time.Time) float64 {
			if bad(t) {
				return usual(t) * left
			}
			return usual(t)
		}
	}
	for _, c := range []struct {
		shape
		kind Kind
		by   time.Duration // 最晚
	}{
		{shape{name: "每秒两百个，慢一倍", rate: day(200, 0.7), ms: slowed(lognormal(60, 0.5), 2, bad)}, KindLatency, 15 * time.Minute},
		{shape{name: "每秒一个，慢一倍", rate: day(1.5, 0.5), ms: slowed(lognormal(40, 0.6), 2, bad)}, KindLatency, 20 * time.Minute},
		{shape{name: "十秒一个，慢三倍", rate: steady(0.1), ms: slowed(lognormal(40, 0.6), 3, bad)}, KindLatency, 35 * time.Minute},
		{shape{name: "耗时很散，慢两倍半", rate: day(5, 0.6), ms: slowed(lognormal(60, 1), 2.5, bad)}, KindLatency, 25 * time.Minute},
		{shape{name: "一小时里慢到三倍", rate: day(5, 0.6), ms: func(t time.Time, rng *rand.Rand) float64 {
			return 50 * math.Exp(0.6*rng.NormFloat64()) * rises(time.Hour, 1, 3)(t)
		}}, KindLatency, 50 * time.Minute},
		{shape{name: "错误率到百分之三", rate: day(3, 0.5), ms: lognormal(40, 0.6), fails: rises(time.Second, 0.002, 0.03)}, KindErrors, 15 * time.Minute},
		{shape{name: "请求少，错误率到百分之五", rate: steady(0.2), ms: lognormal(40, 0.6), fails: rises(time.Second, 0.002, 0.05)}, KindErrors, 45 * time.Minute},
		{shape{name: "平时百分之一，到百分之八", rate: day(3, 0.5), ms: lognormal(40, 0.6), fails: rises(time.Second, 0.01, 0.08)}, KindErrors, 20 * time.Minute},
		{shape{name: "三成失败", rate: day(3, 0.5), ms: lognormal(40, 0.6), fails: rises(time.Second, 0.002, 0.3)}, KindErrors, 5 * time.Minute},
		{shape{name: "归零", rate: drops(day(3, 0.5), 0), ms: lognormal(40, 0.6)}, KindRequests, 7 * time.Minute},
		{shape{name: "只剩一成", rate: drops(day(3, 0.5), 0.1), ms: lognormal(40, 0.6)}, KindRequests, 20 * time.Minute},
		{shape{name: "错误日志多了", rate: day(3, 0.5), ms: lognormal(40, 0.6), logs: rises(time.Second, 0.02, 0.6)}, KindLogs, 15 * time.Minute},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			for seed := range uint64(3) {
				var found *simFinding
				for _, f := range play(t, c.shape, seed, 6*time.Hour) {
					switch {
					case f.Kind == c.kind && !f.at.Before(broke) && found == nil:
						found = &f
					case f.at.Before(broke) || f.at.After(healed):
						t.Errorf("第 %d 份：没坏的时候也报了 %s：%s", seed, f.at.Format("15:04"), f.Detail)
					}
				}
				if found == nil {
					t.Errorf("第 %d 份：没报", seed)
					continue
				}
				if took := found.at.Sub(broke); took > c.by {
					t.Errorf("第 %d 份：%v 才报，最晚 %v", seed, took, c.by)
				}
				if early := broke.Sub(found.Since); early > 2*time.Minute || found.Since.Sub(broke) > 25*time.Minute {
					t.Errorf("第 %d 份：说从 %s 起，其实 %s", seed, found.Since.Format("15:04"), broke.Format("15:04"))
				}
				if found.until.Before(healed) || found.until.After(healed.Add(20*time.Minute)) {
					t.Errorf("第 %d 份：%s 修好，报到 %s", seed, healed.Format("15:04"), found.until.Format("15:04"))
				}
			}
		})
	}
}

// 最近 5 分钟是由前后几份 15 分钟合计减出来的：坏一分钟，6 分钟之后就看不到了（15 分钟合计里还在）；一直坏着的一直在
func TestRecent_FromRollingWindows(t *testing.T) {
	rng := rand.New(rand.NewPCG(9, 9))
	at, r := simEpoch, ring{}
	var slots []float64
	bad := func(i int) float64 {
		if (i >= 200 && i < 202) || i >= 260 {
			return 40
		}
		return 0.2
	}
	for i := range 330 {
		slots = append(slots, poissonOf(rng, bad(i)))
		sum := 0.0
		for _, n := range slots[max(len(slots)-30, 0):] {
			sum += n
		}
		at = at.Add(simSlot)
		r.push(reading{at: at, n: 1000, errs: sum})
		if i < 150 {
			continue
		}
		want := 0.0
		for _, n := range slots[len(slots)-10:] {
			want += n
		}
		if got := r.recent(errorsOf); math.Abs(got-want) > 3+0.15*want { // 一小时以前的按三分之一估
			t.Errorf("第 %d 格：最近 5 分钟 %v 个，减出来的是 %v", i, want, got)
		}
	}
}
