package memoryfill

import (
	"time"

	"AtlHyper/model_v3/cluster"
)

// sayAgain 一个工作负载一天最多说一次：漏满了被终止、重启、又漏满的，一天里会来好几轮
const sayAgain = 24 * time.Hour

// said 一个工作负载上一次告诉人是什么时候；Going = 说的那一次还没结束
type said struct {
	At    time.Time
	Going bool
}

// decideQuiet 这一轮在涨的几处哪些不用再告诉人；到了一天的又说一次
func (c *clusterMemory) decideQuiet(found []Finding, now time.Time) {
	rising := map[string]bool{}
	for i := range found {
		owner := found[i].Subject
		rising[owner] = true
		last := c.said[owner]
		switch {
		case last != nil && last.Going:
		case last != nil && now.Sub(last.At) < sayAgain:
			found[i].Quiet = true
		default:
			c.said[owner] = &said{At: now, Going: true}
		}
	}
	for owner, last := range c.said {
		if !rising[owner] {
			last.Going = false
		}
		if !last.Going && now.Sub(last.At) >= sayAgain {
			delete(c.said, owner)
		}
	}
}

// changedByHand 新起来的这个容器换了镜像、或上限比以前高：人动过了，又快满的重新说，不算在一天一次里
func (c *clusterMemory) changedByHand(s *series, con *cluster.PodContainerDetail, now time.Time) {
	l, image := c.levelOf(s.subject, s.Container, now), con.ConfiguredImage()
	if l.Image != "" && (l.Image != image || s.Limit > l.Limit) {
		delete(c.said, s.subject)
	}
	l.Image, l.Limit = image, s.Limit
}
