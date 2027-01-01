package sustained

import (
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// UsuallyFailing 这个服务平时就有这么些失败：requests 个请求里失败 failures 个，按它平时的失败比例碰巧也凑得出来（aiops.FailuresByChance）
func (t *Tracker) UsuallyFailing(clusterID, serviceKey, entity string, requests, failures int64, now time.Time) bool {
	return t.asUsual(clusterID, failingKey(entity), now, func(c *clusterTrack, before time.Time) bool {
		rate, ok := c.hours.usualAt(serviceKey, now, before).typical(func(h *hourOf) (float64, bool) {
			if h.stats.Count < minHour {
				return 0, false
			}
			return h.errorRate(), true
		})
		if m := c.mixAt(serviceKey, now, before); ok && m != nil { // 平时就失败多的接口多了：照各接口平时的样子，这批请求就该失败这么多
			// 各接口占几成是整个窗口（15 分钟）的，失败多少也按同一个窗口的比：requests 可能只是最近几分钟的
			last := c.tracks[serviceKey].ring[len(c.tracks[serviceKey].ring)-1]
			if share := m.failingShare(); share > rate && last.errs <= usualSlack*share*last.n {
				return true
			}
		}
		if level := c.level(serviceKey, KindErrors); level != nil && requests > 0 && float64(failures)/float64(requests) < AcceptedErrorLine(max(rate, level.value/100)) {
			return true
		}
		return ok && aiops.FailuresByChance(requests, failures, rate)
	})
}
