package sustained

import (
	"time"

	logmodel "AtlHyper/model_v3/log"
)

// usually_slow.go 服务 P99 五秒、集群错误日志五百条这两条线：出报表、等模型回话的服务平时就慢，话多的集群平时就有几百条错误日志

const (
	// OverUsualTimes 过了线，还要到平时的这么多倍才算：请求少的服务，十五分钟的 P99 就是最慢的那一两个，自己就会差出一两倍。
	// 平时不到线的三分之一的，照旧一过线就算；在这中间的，比平时慢一半、满十分钟由「持续变差」报
	OverUsualTimes = 3
)

// UsuallySlow 这个服务平时的 P99 就在 p99Ms 上下（不到它的 OverUsualTimes 分之一不算）。没有平时可比的（新服务、刚装上）为假：
// 一上来就慢得离谱的不能漏
func (t *Tracker) UsuallySlow(clusterID, serviceKey, entity string, p99Ms float64, now time.Time) bool {
	return t.usually(clusterID, entity, now, p99Ms, func(c *clusterTrack, before time.Time) (float64, bool) {
		v, ok := c.hours.usualAt(serviceKey, now, before).typical(func(h *hourOf) (float64, bool) { return h.p99, h.stats.Count > 0 })
		if m := c.mixAt(serviceKey, now, before); ok && m != nil { // 平时就慢的接口多了
			v = max(v, m.p99())
		}
		if level := c.level(serviceKey, KindLatency); level != nil {
			return max(v, level.p99), true
		}
		return v, ok
	})
}

// UsuallyLogging 这个集群平时最近 5 分钟（logmodel.SummaryWindow）就有 count 条上下的错误日志；没有平时可比的为假
func (t *Tracker) UsuallyLogging(clusterID string, count float64, now time.Time) bool {
	return t.usually(clusterID, clusterLogs, now, count, func(c *clusterTrack, before time.Time) (float64, bool) {
		perHour, ok := c.hours.usualAt(everyService, now, before).typical(func(h *hourOf) (float64, bool) { return h.logs, h.logsRead })
		accepted := 0.0 // 几个服务的错误日志被认作了新的平时：整个集群的也跟着多这么多
		for _, tr := range c.tracks {
			if level := tr.kinds[KindLogs].top(); level != nil {
				accepted += level.value
			}
			accepted += tr.mixLogs
		}
		return perHour*logmodel.SummaryWindow.Hours() + accepted, ok
	})
}

// usually value 是不是没到平时的 OverUsualTimes 倍
func (t *Tracker) usually(clusterID, key string, now time.Time, value float64, usual func(c *clusterTrack, before time.Time) (float64, bool)) bool {
	return t.asUsual(clusterID, key, now, func(c *clusterTrack, before time.Time) bool {
		v, ok := usual(c, before)
		return ok && value < OverUsualTimes*v
	})
}
