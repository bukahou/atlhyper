package sustained

import (
	"testing"
	"time"

	"AtlHyper/common/norace"
)

// 坏了几分钟就好了的：好了两分半之后（坏得比 5 分钟短的，从出事起 6 分钟）不再给新证据，不会因此告诉人
func TestBriefTroubleIsNotNewEvidenceOnceOver(t *testing.T) {
	if norace.Rerun(t, "TestBriefTroubleIsNotNewEvidenceOnceOver") {
		return
	}
	begin := simEpoch.Add(simStart)
	broke := begin.Add(2*time.Hour + 7*time.Minute)
	usual := day(4, 0.3)
	for _, lasts := range []time.Duration{2 * time.Minute, 4 * time.Minute, 11 * time.Minute, 16 * time.Minute} {
		over := broke.Add(max(lasts+150*time.Second, 6*time.Minute))
		bad := func(t time.Time) bool { return !t.Before(broke) && t.Before(broke.Add(lasts)) }
		when := func(worse, fine float64) func(time.Time) float64 {
			return func(t time.Time) float64 {
				if bad(t) {
					return worse
				}
				return fine
			}
		}
		for _, s := range []shape{
			{name: "失败", rate: usual, ms: lognormal(40, 0.6), fails: when(0.3, 0.002)},
			{name: "少量失败", rate: usual, ms: lognormal(40, 0.6), fails: when(0.06, 0.002)},
			{name: "慢三倍", rate: usual, ms: slowed(lognormal(60, 0.5), 3, bad)},
			{name: "错误日志", rate: usual, ms: lognormal(40, 0.6), logs: when(0.8, 0.02)},
			{name: "没有请求", rate: func(t time.Time) float64 { return usual(t) * when(0, 1)(t) }, ms: lognormal(40, 0.6)},
		} {
			t.Run(s.name+" "+lasts.String(), func(t *testing.T) {
				t.Parallel()
				for seed := range uint64(3) {
					for _, f := range play(t, s, seed, 3*time.Hour) {
						if f.fresh.After(over) {
							t.Errorf("第 %d 份：%s 就好了，%s 还当成新的坏的：%s", seed, broke.Add(lasts).Format("15:04:05"), f.fresh.Format("15:04:05"), f.Detail)
						}
					}
				}
			})
		}
	}
}

// 一直坏着、一阵多一阵少的，照样到得了告诉人那一步
func TestLastingTroubleStaysNewEvidence(t *testing.T) {
	if norace.Rerun(t, "TestLastingTroubleStaysNewEvidence") {
		return
	}
	broke := simEpoch.Add(simStart + 2*time.Hour + 7*time.Minute)
	minutes := func(t time.Time) float64 { return t.Sub(broke).Minutes() }
	for _, c := range []struct {
		name  string
		fails func(m float64) float64
		by    float64 // 最晚第几分钟之前要有开了满 5 分钟之后的新证据
	}{
		{"一直两成", func(float64) float64 { return 0.2 }, 12},
		{"一直百分之三", func(float64) float64 { return 0.03 }, 30},
		{"一阵多一阵少", func(m float64) float64 {
			if int(m)%4 < 2 {
				return 0.3
			}
			return 0.05
		}, 15},
		{"先是一半失败，两分钟后停在百分之六", func(m float64) float64 {
			if m < 2 {
				return 0.5
			}
			return 0.06
		}, 25},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			for seed := range uint64(3) {
				told := -1.0
				for _, f := range play(t, shape{name: c.name, rate: day(4, 0.3), ms: lognormal(40, 0.6), fails: func(at time.Time) float64 {
					if at.Before(broke) {
						return 0.002
					}
					return c.fails(minutes(at))
				}}, seed, 4*time.Hour) {
					if f.Kind == KindErrors && !f.escalates.IsZero() && told < 0 {
						told = minutes(f.escalates)
					}
				}
				if told < 0 || told > c.by {
					t.Errorf("第 %d 份：第 %.1f 分钟才够告诉人（负的是一直没够），最晚 %v", seed, told, c.by)
				}
			}
		})
	}
}
