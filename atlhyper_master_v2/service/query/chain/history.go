package chain

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/agentquery"
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/callgraph"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/slo"
)

// HistoryReader 按事件自己的时间轴经 Agent 取历史曲线（chainsource.AgentEvidenceReader 满足）
type HistoryReader interface {
	ServiceSeries(ctx context.Context, clusterID, namespace, service string, from, to time.Time, step time.Duration) (*apm.ServiceTimeSeries, error)
	IngressSeries(ctx context.Context, clusterID string, from, to time.Time, step time.Duration) ([]slo.SLOHistoryPoint, error)
	EdgeSeries(ctx context.Context, clusterID, namespace string, from, to time.Time, step time.Duration) (*apm.EdgeSeries, error)
}

// historyTypes 按事件的时间轴另取历史的环（节点只有快照里的最近 1 小时）
var historyTypes = map[string]bool{"ingress": true, "service": true, "dependency": true}

// HistoryStats 一次 WithHistory 问了 Agent 几次、用了多久（记日志用）
type HistoryStats struct {
	Asks    int
	Elapsed time.Duration
}

// axisOf 链的时间轴：各格的时刻、格宽、时刻落在哪一格
func axisOf(c *model.IncidentChain) ([]time.Time, time.Duration, func(time.Time) *int) {
	times := make([]time.Time, len(c.Timestamps))
	for i, s := range c.Timestamps {
		times[i], _ = time.Parse(time.RFC3339, s)
	}
	step := time.Duration(c.Window.StepSeconds) * time.Second
	index := func(t time.Time) *int {
		if step <= 0 || len(times) == 0 || t.Before(times[0]) || !t.Before(times[len(times)-1].Add(step)) {
			return nil
		}
		i := int(t.Sub(times[0]) / step)
		return &i
	}
	return times, step, index
}

// reasonOf 取曲线失败的原因码：Agent 不在线 / 超时 / 其余查询出错
func reasonOf(err error) string {
	switch agentquery.FailureOf(err) {
	case agentquery.FailureOffline:
		return model.ChainReasonAgentOffline
	case agentquery.FailureTimeout:
		return model.ChainReasonTimeout
	}
	return model.ChainReasonQueryFailed
}

// historyLimit 一段历史能不能取：早于保留期、格数超过一次能取的上限时返回原因码
func historyLimit(to time.Time, cells int, now time.Time) string {
	switch {
	case to.Before(now.Add(-command.TelemetryRetention)):
		return model.ChainReasonBeyondRetention
	case cells > command.MaxHistoryBuckets:
		return model.ChainReasonTooLong
	}
	return ""
}

// WithHistory 服务、入口、依赖行（Build 都标了 no_history）：按事件自己的时间轴、同样的格宽经 Agent 另取。
// 每类各问一次：入口一次（各入口一起）、每个服务一次、依赖按调用方的命名空间各一次；依赖行按那一段的调用关系重新挑。
// 依赖行的调用关系按 callgraph.Series 合成（调用方记的为准，snap 用来解析对端；为 nil 时只有被调方记的）。
// 取不到时写真实原因（不在线 / 超时 / 查询出错 / 没有数据 / 早于保留期 / 时间轴太长）。须在 WithExternal、WithRuntime 之前调用
func WithHistory(ctx context.Context, c *model.IncidentChain, detail *aiops.IncidentDetail, hist HistoryReader, snap *cluster.ClusterSnapshot, now time.Time) HistoryStats {
	var stats HistoryStats
	if hist == nil || len(c.Timestamps) == 0 {
		return stats
	}
	var pending []int
	for i, l := range c.Lanes {
		if l.Reason == model.ChainReasonNoHistory && historyTypes[l.Type] {
			pending = append(pending, i)
		}
	}
	if len(pending) == 0 {
		return stats
	}
	times, step, index := axisOf(c)
	from, to := times[0], times[len(times)-1].Add(step)
	if reason := historyLimit(to, len(times), now); reason != "" {
		for _, i := range pending {
			c.Lanes[i].Reason = reason
			c.Lanes[i].Note = noteOf(&c.Lanes[i])
		}
		return stats
	}

	started := time.Now()
	var mu sync.Mutex
	var wg sync.WaitGroup
	ask := func(f func()) {
		stats.Asks++
		wg.Add(1)
		go func() { defer wg.Done(); f() }()
	}
	var ingress []slo.SLOHistoryPoint
	var ingressErr error
	services := map[int]*apm.ServiceTimeSeries{}
	serviceErr := map[int]error{}
	needIngress := false
	for _, i := range pending {
		l := c.Lanes[i]
		switch l.Type {
		case "ingress":
			needIngress = true
		case "service":
			ask(func() {
				s, err := hist.ServiceSeries(ctx, detail.ClusterID, l.Entity.Namespace, l.Entity.Name, from, to, step)
				mu.Lock()
				services[i], serviceErr[i] = s, err
				mu.Unlock()
			})
		}
	}
	if needIngress {
		ask(func() { ingress, ingressErr = hist.IngressSeries(ctx, detail.ClusterID, from, to, step) })
	}
	callers := aiops.ServiceNodeIDSet{}
	namespaces := map[string]bool{}
	for _, m := range detail.Members {
		if m.EntityType == "service" {
			callers.AddKey(m.EntityKey)
			namespaces[m.Namespace] = true
		}
	}
	var edges []apm.EdgeTimeSeries
	var edgeErr error
	edgeAsked, edgeOK := 0, 0
	for ns := range namespaces {
		edgeAsked++
		ask(func() {
			s, err := hist.EdgeSeries(ctx, detail.ClusterID, ns, from, to, step)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				edgeErr = err
				return
			}
			edgeOK++
			edges = append(edges, callgraph.Series(snap, s)...)
		})
	}
	wg.Wait()
	stats.Elapsed = time.Since(started)

	fill := func(l *model.ChainLane, metric *model.ChainMetric, points []point, err error) {
		switch {
		case err != nil:
			l.Reason = reasonOf(err)
		case len(points) == 0:
			l.Reason = model.ChainReasonNoSeries
		default:
			l.Status, l.Reason, l.Metric = "ok", "", metric
			for _, p := range points {
				if k := index(p.at); k != nil {
					v := p.v
					if old := l.Values[*k]; old == nil || v > *old {
						l.Values[*k] = &v
					}
				}
			}
		}
		l.Current = currentOf(l, times)
		l.Note = noteOf(l)
	}
	for _, i := range pending {
		l := &c.Lanes[i]
		switch l.Type {
		case "ingress":
			key := slo.ServiceKey(l.Entity.Namespace, l.Entity.Name)
			var pts []point
			for _, p := range ingress {
				if p.ServiceKey == key {
					pts = append(pts, point{p.Timestamp, p.ErrorRate})
				}
			}
			fill(l, &model.ChainMetric{Key: model.ChainMetricIngressErrorRate, Unit: "percent"}, pts, ingressErr)
		case "service":
			var pts []point
			if s := services[i]; s != nil {
				for _, p := range s.Points {
					pts = append(pts, point{p.Timestamp, p.P95Ms})
				}
			}
			fill(l, &model.ChainMetric{Key: model.ChainMetricServiceP95, Unit: "ms"}, pts, serviceErr[i])
		case "dependency":
			if edgeAsked == 0 {
				l.Reason = model.ChainReasonNoSeries
			} else if edgeOK == 0 {
				l.Reason = reasonOf(edgeErr)
			}
			l.Note = noteOf(l)
		}
	}
	if edgeOK > 0 { // 依赖行按那一段的调用关系重新挑（快照里的调用关系是现在的）
		kept := c.Lanes[:0]
		for _, l := range c.Lanes {
			if l.Type != "dependency" {
				kept = append(kept, l)
			}
		}
		c.Lanes = append(kept, historyDependencyLanes(detail.Members, callers, edges, len(times), index, times, fill)...)
		sortLanes(c.Lanes)
	}
	return stats
}

// historyDependencyLanes 那一段里成员服务调用的下游（下游本身是成员的不算）：几个成员调同一个下游取调用最多的那条，最多 maxDependencyLanes 个
func historyDependencyLanes(members []aiops.IncidentMember, callers aiops.ServiceNodeIDSet, edges []apm.EdgeTimeSeries, n int, index func(time.Time) *int, times []time.Time,
	fill func(*model.ChainLane, *model.ChainMetric, []point, error)) []model.ChainLane {
	best := map[string]apm.EdgeTimeSeries{}
	for _, e := range edges {
		if !callers.Has(e.Source) || callers.Has(e.Target) || e.Source == e.Target {
			continue
		}
		if cur, ok := best[e.Target]; !ok || e.Calls > cur.Calls {
			best[e.Target] = e
		}
	}
	picked := make([]apm.EdgeTimeSeries, 0, len(best))
	for _, e := range best {
		picked = append(picked, e)
	}
	sort.Slice(picked, func(i, j int) bool {
		if picked[i].Calls != picked[j].Calls {
			return picked[i].Calls > picked[j].Calls
		}
		return picked[i].Target < picked[j].Target
	})
	if len(picked) > maxDependencyLanes {
		picked = picked[:maxDependencyLanes]
	}
	out := make([]model.ChainLane, 0, len(picked))
	for _, e := range picked {
		dstNs, dstName, _ := strings.Cut(e.Target, "/")
		if e.Kind != callgraph.KindService {
			dstNs, dstName = "", e.Target
		}
		entity := dependencyEntity(dependencyTarget{edge: callgraph.Edge{Source: e.Source, Target: e.Target, TargetNamespace: dstNs, TargetName: dstName, Kind: e.Kind, Calls: e.Calls}})
		lane := model.ChainLane{
			Key: "lane-dep-" + entity.Key, Type: "dependency", Entity: entity, Via: e.Source,
			Values: make([]*float64, n), Role: model.ChainRoleContext, Marks: []model.ChainMark{}, Status: "unavailable",
		}
		pts := make([]point, 0, len(e.Points))
		for _, p := range e.Points {
			pts = append(pts, point{p.At, p.P95Ms})
		}
		fill(&lane, &model.ChainMetric{Key: model.ChainMetricDependencyP95, Unit: "ms"}, pts, nil)
		out = append(out, lane)
	}
	return out
}
