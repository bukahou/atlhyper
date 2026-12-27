package concentrator

import (
	"time"

	"AtlHyper/model_v3/cluster"
)

// SiteMinutes 全站时序留多少分钟（补的时候要这么多）
const SiteMinutes = ringCapacity

// BackfillSite 补上全站时序里没有点的分钟；已经有的（刚量到的）不动
func (c *Concentrator) BackfillSite(points []cluster.SLOSitePoint) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, p := range points {
		minute := alignMinute(p.Timestamp)
		if held := c.siteRing.minutes[int(minute%ringCapacity)]; held < minute {
			p.Timestamp = p.Timestamp.Truncate(time.Minute)
			c.siteRing.put(minute, p)
		}
	}
}
