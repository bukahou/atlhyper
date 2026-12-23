package sustained

import (
	"fmt"
	"testing"
	"time"

	"AtlHyper/common/norace"
)

// 请求少到平时的两成要报，少一半、少四成是常事不报；请求多的、不多的服务都一样
func TestHowManyFewerRequestsCount(t *testing.T) {
	if norace.Rerun(t, "TestHowManyFewerRequestsCount") {
		return
	}
	broke := simEpoch.Add(simStart + 2*time.Hour + 7*time.Minute)
	for perSecond, by := range map[float64]time.Duration{200: 15 * time.Minute, 3: 15 * time.Minute, 0.4: 25 * time.Minute} {
		for _, left := range []float64{0.1, 0.2, 0.5, 0.6} {
			t.Run(fmt.Sprintf("每秒 %v 个剩 %v", perSecond, left), func(t *testing.T) {
				t.Parallel()
				usual := day(perSecond, 0.4)
				rate := func(at time.Time) float64 {
					if at.Before(broke) {
						return usual(at)
					}
					return usual(at) * left
				}
				for seed := range uint64(4) {
					found := play(t, shape{rate: rate, ms: lognormal(40, 0.6)}, seed, 5*time.Hour)
					switch {
					case left >= 0.5:
						for _, f := range found {
							t.Errorf("第 %d 份：剩 %v 也报了：%s", seed, left, f.Detail)
						}
					case len(found) == 0:
						t.Errorf("第 %d 份：没报", seed)
					case found[0].Kind != KindRequests || found[0].at.Sub(broke) > by:
						t.Errorf("第 %d 份：%v 后才报：%s", seed, found[0].at.Sub(broke), found[0].Detail)
					}
				}
			})
		}
	}
}
