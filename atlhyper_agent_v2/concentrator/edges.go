package concentrator

import (
	"sort"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// ring 最近 ringCapacity 分钟、每分钟一点的环形缓冲（同一分钟多次写入取最新）
type ring[T any] struct {
	points  [ringCapacity]T
	minutes [ringCapacity]int64
}

func (r *ring[T]) put(minute int64, pt T) {
	idx := int(minute % ringCapacity)
	r.minutes[idx] = minute
	r.points[idx] = pt
}

// flush 从旧到新取出最近 ringCapacity 分钟里写过的点
func (r *ring[T]) flush(nowMinute int64) []T {
	out := make([]T, 0, ringCapacity)
	for i := 0; i < ringCapacity; i++ {
		m := nowMinute - int64(ringCapacity-1) + int64(i)
		idx := int(m % ringCapacity)
		if idx < 0 {
			idx += ringCapacity
		}
		if r.minutes[idx] == m {
			out = append(out, r.points[idx])
		}
	}
	return out
}

type edgeKey struct{ source, target string }

// IngestEdges 摄入服务拓扑的调用关系（调用方 → 下游服务 / 数据库），每条一个环
func (c *Concentrator) IngestEdges(edges []apm.TopologyEdge, ts time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	minute := alignMinute(ts)
	at := ts.Truncate(time.Minute)
	for _, e := range edges {
		k := edgeKey{e.Source, e.Target}
		r, ok := c.edgeRings[k]
		if !ok {
			r = &ring[cluster.APMEdgePoint]{}
			c.edgeRings[k] = r
		}
		r.put(minute, cluster.APMEdgePoint{Timestamp: at, RPS: e.RPS, AvgMs: e.AvgMs, P95Ms: e.P95Ms, ErrorRate: e.ErrorRate})
	}
}

// FlushEdgeSeries 输出最近 1 小时里有点的调用关系时序（按调用方、下游排好）
func (c *Concentrator) FlushEdgeSeries() []cluster.APMEdgeTimeSeries {
	c.mu.RLock()
	defer c.mu.RUnlock()
	now := alignMinute(time.Now())
	out := make([]cluster.APMEdgeTimeSeries, 0, len(c.edgeRings))
	for k, r := range c.edgeRings {
		if points := r.flush(now); len(points) > 0 {
			out = append(out, cluster.APMEdgeTimeSeries{Source: k.source, Target: k.target, Points: points})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Source != out[j].Source {
			return out[i].Source < out[j].Source
		}
		return out[i].Target < out[j].Target
	})
	return out
}
