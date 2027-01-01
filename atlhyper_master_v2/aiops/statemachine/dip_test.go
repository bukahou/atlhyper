package statemachine

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 往升级计时的时候短暂掉下来：75 秒以内接着计，再久、或低到算恢复的从头来；开事件的计时一点都不容
func TestDip_OnlyWhileEscalating(t *testing.T) {
	const high, mid, low, raised = 0.7, 0.4, 0.1, 0.3
	type part struct {
		risk float64
		secs int
	}
	repeat := func(n int, parts ...part) (out []part) {
		for range n {
			out = append(out, parts...)
		}
		return out
	}
	opened := part{raised, 130} // 先开着，还不够升级
	for _, c := range []struct {
		name  string
		parts []part
		want  aiops.EntityState
	}{
		{"一直高五分钟", []part{opened, {high, 310}}, aiops.StateIncident},
		{"每分钟掉下来四十秒", append([]part{opened}, repeat(6, part{high, 20}, part{mid, 40})...), aiops.StateIncident},
		{"每次掉下来一分半", append([]part{opened}, repeat(6, part{high, 60}, part{mid, 90})...), aiops.StateWarning},
		{"掉到算恢复的程度", append([]part{opened}, repeat(6, part{high, 40}, part{low, 30})...), aiops.StateWarning},
		{"还没开事件，每分钟掉下来四十秒", repeat(10, part{raised, 20}, part{0.18, 40}), aiops.StateHealthy},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			for _, p := range c.parts {
				for range p.secs / 10 {
					f.evaluate(selfRisk("shop/deployment/cart", p.risk))
					f.clock.Advance(10 * time.Second)
				}
			}
			if got := f.state("shop/deployment/cart"); got != c.want {
				t.Errorf("停在 %s，应为 %s", got, c.want)
			}
		})
	}
}
