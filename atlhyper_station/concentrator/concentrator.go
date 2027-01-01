// Package concentrator 本地时序聚合器（类 Datadog Concentrator）
//
// 维护最近 1 小时的降采样数据，每次快照时输出预聚合时序。
// 采用 1 分钟粒度环形缓冲，Agent 每 10s 采集一次，
// 同一分钟内多次写入取最新值（GAUGE 语义）。
package concentrator

import (
	"sync"
	"time"

	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
	"AtlHyper/model/metrics"
	"AtlHyper/model/slo"
)

const ringCapacity = 60 // 60 分钟 = 1 小时

// Concentrator 本地时序聚合器
type Concentrator struct {
	nodeRings map[string]*ring[cluster.NodeMetricsPoint]
	sloRings  map[string]*ring[cluster.SLOTimePoint]
	siteRing  ring[cluster.SLOSitePoint] // 全站（各入口合起来）
	apmRings  map[apm.ServiceRef]*ring[cluster.APMTimePoint]
	mu        sync.RWMutex
}

// NewConcentrator 创建 Concentrator
func NewConcentrator() TimeSeriesAggregator {
	return &Concentrator{
		nodeRings: make(map[string]*ring[cluster.NodeMetricsPoint]),
		sloRings:  make(map[string]*ring[cluster.SLOTimePoint]),
		apmRings:  make(map[apm.ServiceRef]*ring[cluster.APMTimePoint]),
	}
}

// Ingest 摄入当前 OTel 快照数据，更新时序环
func (c *Concentrator) Ingest(
	nodes []metrics.NodeMetrics,
	sloIngress []slo.IngressSLO,
	apmServices []apm.APMService,
	ts time.Time,
) {
	c.mu.Lock()
	defer c.mu.Unlock()

	minute := alignMinute(ts)
	truncated := ts.Truncate(time.Minute)

	// 节点指标（25 字段）
	for i := range nodes {
		node := &nodes[i]
		if !node.HasRates(metrics.SectionCPU) {
			continue // 一个点里有一样还不知道就不给这个点，不拿 0 充数
		}
		held, ok := c.nodeRings[node.NodeName]
		if !ok {
			held = &ring[cluster.NodeMetricsPoint]{}
			c.nodeRings[node.NodeName] = held
		}

		held.put(minute, NodePoint(node, truncated))
	}

	// SLO Ingress
	for i := range sloIngress {
		svc := &sloIngress[i]
		held, ok := c.sloRings[svc.ServiceKey]
		if !ok {
			held = &ring[cluster.SLOTimePoint]{}
			c.sloRings[svc.ServiceKey] = held
		}
		held.put(minute, cluster.SLOTimePoint{
			Timestamp: truncated,
			RPS:       svc.RPS,
			ErrorRate: svc.ErrorRate,
		})
	}

	// 全站：各入口这一刻合起来（P95 由延迟桶相加后取分位）；这一轮没有入口数据时不记
	if len(sloIngress) > 0 {
		site := slo.SiteNow(sloIngress)
		pt := cluster.SLOSitePoint{Timestamp: truncated, RPS: site.RPS, ErrorRate: site.ErrorRate}
		if site.P95Known {
			p95 := site.P95Ms
			pt.P95Ms = &p95
		}
		c.siteRing.put(minute, pt)
	}

	// APM Services（8 字段）
	for i := range apmServices {
		svc := &apmServices[i]
		// 按（命名空间，服务名，环境）分：不同命名空间、不同环境里的同名服务各有各的曲线
		key := svc.Ref()
		held, ok := c.apmRings[key]
		if !ok {
			held = &ring[cluster.APMTimePoint]{}
			c.apmRings[key] = held
		}
		held.put(minute, cluster.APMTimePoint{
			Timestamp:   truncated,
			RPS:         svc.RPS,
			SuccessRate: svc.SuccessRate,
			AvgMs:       svc.AvgDurationMs,
			P50Ms:       svc.P50Ms,
			P95Ms:       svc.P95Ms,
			P99Ms:       svc.P99Ms,
			ErrorCount:  svc.EstimatedErrors(),
			Weight:      svc.Weight,
		})
	}
}

// FlushNodeSeries 输出所有节点的预聚合时序
func (c *Concentrator) FlushNodeSeries() []cluster.NodeMetricsTimeSeries {
	c.mu.RLock()
	defer c.mu.RUnlock()

	result := make([]cluster.NodeMetricsTimeSeries, 0, len(c.nodeRings))
	now := alignMinute(time.Now())
	for name, held := range c.nodeRings {
		points := held.flush(now)
		if len(points) > 0 {
			result = append(result, cluster.NodeMetricsTimeSeries{
				NodeName: name,
				Points:   points,
			})
		}
	}
	return result
}

// FlushSLOSeries 输出所有服务的预聚合 SLO 时序
func (c *Concentrator) FlushSLOSeries() []cluster.SLOServiceTimeSeries {
	c.mu.RLock()
	defer c.mu.RUnlock()

	result := make([]cluster.SLOServiceTimeSeries, 0, len(c.sloRings))
	now := alignMinute(time.Now())
	for name, held := range c.sloRings {
		points := held.flush(now)
		if len(points) > 0 {
			result = append(result, cluster.SLOServiceTimeSeries{
				ServiceName: name,
				Points:      points,
			})
		}
	}
	return result
}

// FlushSiteSeries 输出全站的预聚合时序
func (c *Concentrator) FlushSiteSeries() []cluster.SLOSitePoint {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.siteRing.flush(alignMinute(time.Now()))
}

// FlushAPMSeries 输出所有服务的预聚合 APM 时序
func (c *Concentrator) FlushAPMSeries() []cluster.APMServiceTimeSeries {
	c.mu.RLock()
	defer c.mu.RUnlock()

	result := make([]cluster.APMServiceTimeSeries, 0, len(c.apmRings))
	now := alignMinute(time.Now())
	for ref, held := range c.apmRings {
		points := held.flush(now)
		if len(points) > 0 {
			result = append(result, cluster.APMServiceTimeSeries{
				ServiceName: ref.Name,
				Namespace:   ref.Namespace,
				Environment: ref.Environment,
				Points:      points,
			})
		}
	}
	return result
}

// alignMinute 截断到分钟边界（Unix 分钟数）
func alignMinute(ts time.Time) int64 {
	return ts.Unix() / 60
}
