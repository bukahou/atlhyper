package concentrator

import (
	"time"

	"AtlHyper/model_v3/cluster"
)

// KeptMinutes 各种时序留多少分钟（补的时候要这么多）
const KeptMinutes = ringCapacity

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

// BackfillNode 补上一台节点时序里没有点的分钟；已经有的（刚量到的）不动
func (c *Concentrator) BackfillNode(name string, points []cluster.NodeMetricsPoint) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ring := c.nodeRings[name]
	if ring == nil {
		ring = &nodeMetricsRing{}
		c.nodeRings[name] = ring
	}
	for _, p := range points {
		if minute := alignMinute(p.Timestamp); ring.minutes[int(minute%ringCapacity)] < minute {
			p.Timestamp = p.Timestamp.Truncate(time.Minute)
			ring.put(minute, p)
		}
	}
}
