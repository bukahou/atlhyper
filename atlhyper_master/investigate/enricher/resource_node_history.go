// atlhyper_master_v2/aiops/enricher/resource_node_history.go
// 调查上下文的节点走势：快照里每分钟一点的序列只留最近约 1 小时，盖不住「这一轮起点前 2 小时」的那一段
// 经 Agent 查节点历史 —— 与基础设施页看 60 分钟以上节点历史同一条指令（query_metrics / get_history，
// 6 小时以内每分钟一点），每台节点一次、并行、共用一个时限，有缓存。查失败、超时、没接上都写明拿不到与原因
package enricher

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/intake/agentquery"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/metrics"
)

const (
	// nodeHistoryTimeout 几台节点的历史一起查，共用这个时限（与 Pod 曲线相同）
	nodeHistoryTimeout = 10 * time.Second
	// nodeHistoryMaxSince 节点历史最多回看多久：get_history 从现在往前算，起点越早查得越多、点也越稀；再早的不查，写明
	nodeHistoryMaxSince = 24 * time.Hour
	// nodeHistorySinceStep 回看时长向上取整到它：同一段时间里几次组装上下文（后台分析、深度分析）的查询条件相同，缓存才命中
	nodeHistorySinceStep = 5 * time.Minute
	// 缓存：时间段已经过去的结果不再变，缓存久一些；还在进行的缓存一分钟
	nodeHistoryLiveTTL      = time.Minute
	nodeHistorySettledTTL   = 10 * time.Minute
	nodeHistorySettledAfter = 2 * time.Minute
)

// AgentQuerySource 经 Agent 的只读查询（agentquery.Runner 满足）
type AgentQuerySource interface {
	RunInto(ctx context.Context, clusterID, action string, q command.QueryParams, ttl time.Duration, out any) error
}

// SetNodeHistory 接上经 Agent 的节点历史：调查上下文的节点走势在快照盖不住时查
func (e *Enricher) SetNodeHistory(src AgentQuerySource) { e.nodeHistory = src }

// fillNodeTrend 快照里这台节点每分钟一点的序列，取时间段内的；起点没盖住时记下缺的那一段（之后由节点历史补）
func fillNodeTrend(r *nodeResource, snap *cluster.ClusterSnapshot, from, to time.Time) {
	r.gapUntil = to
	if snap == nil || snap.OTel == nil {
		r.snapNote = "没有读到集群快照"
		return
	}
	for _, n := range snap.OTel.MetricsNodes {
		if n.NodeName == r.node {
			r.totalBytes = n.Memory.TotalBytes
		}
	}
	var series *cluster.NodeMetricsTimeSeries
	for i := range snap.OTel.NodeMetricsSeries {
		if snap.OTel.NodeMetricsSeries[i].NodeName == r.node {
			series = &snap.OTel.NodeMetricsSeries[i]
		}
	}
	if series == nil || len(series.Points) == 0 {
		r.snapNote = "快照里没有这台节点的指标"
		return
	}
	for _, p := range series.Points {
		if p.Timestamp.Before(from) || p.Timestamp.After(to) {
			continue
		}
		r.memPts = append(r.memPts, trendPoint{p.Timestamp, 100 - p.MemPct})
		r.cpuPts = append(r.cpuPts, trendPoint{p.Timestamp, p.CPUPct})
	}
	if len(r.memPts) == 0 {
		r.snapNote = fmt.Sprintf("快照里只留最近一段（最早一点在 %s），这段时间的已不在了", series.Points[0].Timestamp.UTC().Format(time.RFC3339))
		return
	}
	r.gapUntil = time.Time{}
	if first := r.memPts[0].at; first.After(from.Add(2 * time.Minute)) {
		r.gapUntil = first
	}
}

// summarize 收集好的点算成走势；一点都没有时写明拿不到（快照与节点历史各自的原因）
func (r *nodeResource) summarize() {
	if r.missing != "" {
		return
	}
	if len(r.memPts) == 0 {
		var why []string
		for _, s := range []string{r.snapNote, r.gapNote} {
			if s != "" {
				why = append(why, s)
			}
		}
		r.missing = strings.Join(why, "；")
		return
	}
	r.memAvail, r.cpu = summarizeTrend(r.memPts), summarizeTrend(r.cpuPts)
}

// fillFromNodeHistory 快照盖不住时间段起点的节点：查节点历史，把 [from, gapUntil) 的点补在前面；拿不到时记下原因
func fillFromNodeHistory(ctx context.Context, src AgentQuerySource, clusterID string, nodes []nodeResource, from, to, now time.Time) {
	var need []*nodeResource
	for i := range nodes {
		if r := &nodes[i]; r.node != "" && r.missing == "" && !r.gapUntil.IsZero() {
			need = append(need, r)
		}
	}
	if len(need) == 0 {
		return
	}
	since := roundUpDuration(now.Sub(from), nodeHistorySinceStep)
	for _, r := range need {
		switch {
		case src == nil:
			r.gapNote = "没有接上节点历史"
		case since > nodeHistoryMaxSince:
			r.gapNote = "节点历史只回看 24 小时，这一段更早"
		}
	}
	if src == nil || since > nodeHistoryMaxSince {
		return
	}
	ttl := nodeHistoryLiveTTL
	if to.Before(now.Add(-nodeHistorySettledAfter)) {
		ttl = nodeHistorySettledTTL
	}
	qctx, cancel := context.WithTimeout(ctx, nodeHistoryTimeout)
	defer cancel()
	var wg sync.WaitGroup
	for _, r := range need {
		wg.Add(1)
		go func(r *nodeResource) {
			defer wg.Done()
			var data map[string][]metrics.Point
			p := command.QueryMetricsParams{SubAction: command.MetricsGetHistory, NodeName: r.node, Since: since.String()}
			if err := src.RunInto(qctx, clusterID, command.ActionQueryMetrics, p, ttl, &data); err != nil {
				log.Warn("查节点历史失败，上下文里写明拿不到", "node", r.node, "err", err)
				r.gapNote = nodeHistoryFailure(err)
				return
			}
			r.mergeHistory(data, from)
		}(r)
	}
	wg.Wait()
}

// mergeHistory 节点历史里 [from, gapUntil) 的点补在快照的点前面（memory 是已用的百分比，与快照同一个口径）
func (r *nodeResource) mergeHistory(data map[string][]metrics.Point, from time.Time) {
	var mem, cpu []trendPoint
	cpuAt := map[time.Time]float64{}
	for _, p := range data["cpu"] {
		cpuAt[p.Timestamp] = p.Value
	}
	// 快照里一点都没有时 gapUntil 就是时间段终点（含）；否则只补到快照最早一点之前
	all := len(r.memPts) == 0
	for _, p := range data["memory"] {
		if p.Timestamp.Before(from) || p.Timestamp.After(r.gapUntil) || (!all && p.Timestamp.Equal(r.gapUntil)) {
			continue
		}
		c, ok := cpuAt[p.Timestamp]
		if !ok {
			continue // 两项按同一格取；缺一项的那一格不用，免得两条曲线的点数对不上
		}
		mem = append(mem, trendPoint{p.Timestamp, 100 - p.Value})
		cpu = append(cpu, trendPoint{p.Timestamp, c})
	}
	if len(mem) == 0 {
		r.gapNote = "节点历史里这一段没有数据"
		return
	}
	r.historyUntil, r.historyStep, r.historyAll = r.gapUntil, minStep(mem), all
	r.memPts, r.cpuPts = append(mem, r.memPts...), append(cpu, r.cpuPts...)
	r.gapUntil = time.Time{}
	if first := mem[0].at; first.After(from.Add(r.historyStep + time.Minute)) {
		r.gapUntil, r.gapNote = first, "节点历史里更早的没有数据"
	}
}

// nodeHistoryFailure 查节点历史没成的原因（按错误类型分，⛔ 不看文字）
func nodeHistoryFailure(err error) string {
	var agentErr *agentquery.AgentError
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "查节点历史超时（" + nodeHistoryTimeout.String() + "）"
	case errors.Is(err, model.ErrClusterOffline):
		return "查节点历史失败：集群离线"
	case errors.As(err, &agentErr):
		return "查节点历史失败（Station 报 " + agentErr.Code + "）"
	}
	return "查节点历史失败"
}

// minStep 相邻两点最小的间隔（节点历史的粒度由 Agent 按回看时长定）；只有一点时按一分钟
func minStep(pts []trendPoint) time.Duration {
	step := time.Duration(0)
	for i := 1; i < len(pts); i++ {
		if d := pts[i].at.Sub(pts[i-1].at); d > 0 && (step == 0 || d < step) {
			step = d
		}
	}
	if step == 0 {
		return time.Minute
	}
	return step
}

func roundUpDuration(d, step time.Duration) time.Duration {
	if rem := d % step; rem != 0 {
		return d + step - rem
	}
	return d
}
