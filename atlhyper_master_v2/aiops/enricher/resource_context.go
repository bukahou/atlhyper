// atlhyper_master_v2/aiops/enricher/resource_context.go
// 调查上下文：事件对象所在节点在这一轮起点前后的资源走势、事件 Pod 自己的内存曲线
//
// 节点数据取快照里 Agent 预聚合的每分钟一点（最近约 1 小时，不另查）；Pod 的内存曲线经 Agent 取 kubelet 统计
// （与事件页 Pod 一环同一个出处，有短缓存）。数从这里算好（起止、最低 / 最高、走势），模型直接引用；
// 拿不到的写明拿不到 —— 模型曾只凭节点风险分是 0 就写「不是节点层面的问题」，也曾把没画出来的内存曲线当成查过了
package enricher

import (
	"context"
	"fmt"
	"sort"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/podmetrics"
	"AtlHyper/model_v3/cluster"
)

const (
	// 看这一轮起点前后多久（终点不晚于现在）
	resourceLookBefore = 30 * time.Minute
	resourceLookAfter  = 30 * time.Minute
	maxResourceNodes   = 3 // 最多看几台节点
	maxResourcePods    = 2 // 最多读几个事件 Pod 的内存曲线（每个一次 Agent 查询）
	podSeriesTimeout   = 10 * time.Second
)

// PodSeriesReader Pod 的资源曲线（podmetrics.Service 满足）
type PodSeriesReader interface {
	PodSeries(ctx context.Context, clusterID, namespace, pod, metric string, w podmetrics.Window) (*model.PodSeriesView, error)
}

// SetPodMetrics 接上 Pod 的资源曲线：调查上下文写事件 Pod 的内存走势，没采到时写明
func (e *Enricher) SetPodMetrics(r PodSeriesReader) { e.podSeries = r }

// resourceInput 收集资源证据要的东西
type resourceInput struct {
	clusterID string
	entities  []*database.AIOpsIncidentEntity
	round     time.Time // 这一轮的起点
	now       time.Time
	snap      *cluster.ClusterSnapshot
	podSeries PodSeriesReader // nil = 没接上
	// incidents 这段时间开立的事件（认同类 Pod 有没有开事件）；incidentsUnknown = 读不出（不说「没有事件」）
	incidents        []*database.AIOpsIncident
	incidentsUnknown bool
}

// resourceEvidence 资源证据（时间是原值，渲染时换时区）
type resourceEvidence struct {
	from, to time.Time
	nodes    []nodeResource
	pods     []podMemory
	peers    *peerEvidence
}

type nodeResource struct {
	node    string   // 空 = 认不出节点
	pods    []string // 在这台节点上的事件 Pod（实体键）
	missing string   // 拿不到的原因；空 = 有数据
	// partialFrom 快照里最早一点晚于时间段起点时为它（起点到它之间拿不到）
	partialFrom time.Time
	memAvail    trendSummary // 可用内存百分比
	cpu         trendSummary
	totalBytes  int64
}

type podMemory struct {
	pod      string // 实体键
	failed   bool
	empty    bool
	unwired  bool
	sum      trendSummary // 字节
	limit    *float64
	maxRatio *float64
}

// gatherResources 收集节点与 Pod 的资源证据、同类 Pod 的状态
func gatherResources(ctx context.Context, in resourceInput) *resourceEvidence {
	ev := &resourceEvidence{from: in.round.Add(-resourceLookBefore), to: in.round.Add(resourceLookAfter)}
	if ev.to.After(in.now) {
		ev.to = in.now
	}
	pods := incidentPods(in.entities)
	ev.nodes = nodeResources(in.snap, in.entities, pods, ev.from, ev.to)
	for i, key := range pods {
		if i == maxResourcePods {
			break
		}
		ev.pods = append(ev.pods, readPodMemory(ctx, in.podSeries, in.clusterID, key, ev.from, ev.to))
	}
	ev.peers = collectPeers(in.snap, pods, in.incidents)
	if ev.peers != nil {
		ev.peers.incidentsUnknown = in.incidentsUnknown
	}
	return ev
}

// incidentPods 事件里的 Pod 实体（根因在前）
func incidentPods(entities []*database.AIOpsIncidentEntity) []string {
	var out []string
	seen := map[string]bool{}
	add := func(e *database.AIOpsIncidentEntity) {
		if _, typ, _ := aiops.SplitEntityKey(e.EntityKey); typ == "pod" && !seen[e.EntityKey] {
			seen[e.EntityKey] = true
			out = append(out, e.EntityKey)
		}
	}
	for _, e := range entities {
		if e.Role == "root_cause" {
			add(e)
		}
	}
	for _, e := range entities {
		add(e)
	}
	return out
}

// nodeResources 事件 Pod 所在的节点与事件里的节点（最多 maxResourceNodes 台）
func nodeResources(snap *cluster.ClusterSnapshot, entities []*database.AIOpsIncidentEntity, pods []string, from, to time.Time) []nodeResource {
	var order []string
	byNode := map[string]*nodeResource{}
	add := func(node, pod string) {
		r := byNode[node]
		if r == nil {
			r = &nodeResource{node: node}
			byNode[node] = r
			order = append(order, node)
		}
		if pod != "" {
			r.pods = append(r.pods, pod)
		}
	}
	var unknown []string
	for _, key := range pods {
		if node := podNode(snap, key); node != "" {
			add(node, key)
		} else {
			unknown = append(unknown, key)
		}
	}
	for _, e := range entities {
		if _, typ, name := aiops.SplitEntityKey(e.EntityKey); typ == "node" {
			add(name, "")
		}
	}
	var out []nodeResource
	for _, node := range order {
		if len(out) == maxResourceNodes {
			break
		}
		r := byNode[node]
		fillNodeTrend(r, snap, from, to)
		out = append(out, *r)
	}
	if len(unknown) > 0 {
		out = append(out, nodeResource{pods: unknown, missing: "认不出所在的节点（Pod 已不在现在的快照里）"})
	}
	return out
}

func podNode(snap *cluster.ClusterSnapshot, podKey string) string {
	if snap == nil {
		return ""
	}
	ns, _, name := aiops.SplitEntityKey(podKey)
	for i := range snap.Pods {
		if p := &snap.Pods[i].Summary; p.Namespace == ns && p.Name == name {
			return p.NodeName
		}
	}
	return ""
}

// fillNodeTrend 快照里这台节点每分钟一点的序列，取时间段内的算走势
func fillNodeTrend(r *nodeResource, snap *cluster.ClusterSnapshot, from, to time.Time) {
	if snap == nil || snap.OTel == nil {
		r.missing = "没有读到集群快照"
		return
	}
	var series *cluster.NodeMetricsTimeSeries
	for i := range snap.OTel.NodeMetricsSeries {
		if snap.OTel.NodeMetricsSeries[i].NodeName == r.node {
			series = &snap.OTel.NodeMetricsSeries[i]
		}
	}
	if series == nil || len(series.Points) == 0 {
		r.missing = "快照里没有这台节点的指标"
		return
	}
	var mem, cpu []trendPoint
	for _, p := range series.Points {
		if p.Timestamp.Before(from) || p.Timestamp.After(to) {
			continue
		}
		mem = append(mem, trendPoint{p.Timestamp, 100 - p.MemPct})
		cpu = append(cpu, trendPoint{p.Timestamp, p.CPUPct})
	}
	if len(mem) == 0 {
		r.missing = fmt.Sprintf("快照里只留最近一段（最早一点在 %s），这段时间的已不在了", series.Points[0].Timestamp.UTC().Format(time.RFC3339))
		return
	}
	if first := mem[0].at; first.After(from.Add(2 * time.Minute)) {
		r.partialFrom = first
	}
	r.memAvail, r.cpu = summarizeTrend(mem), summarizeTrend(cpu)
	for _, n := range snap.OTel.MetricsNodes {
		if n.NodeName == r.node {
			r.totalBytes = n.Memory.TotalBytes
		}
	}
}

// readPodMemory 一个事件 Pod 在时间段里的内存曲线（经 Agent，有短缓存）
func readPodMemory(ctx context.Context, src PodSeriesReader, clusterID, podKey string, from, to time.Time) podMemory {
	out := podMemory{pod: podKey}
	if src == nil {
		out.unwired = true
		return out
	}
	ns, _, name := aiops.SplitEntityKey(podKey)
	qctx, cancel := context.WithTimeout(ctx, podSeriesTimeout)
	defer cancel()
	view, err := src.PodSeries(qctx, clusterID, ns, name, "memory", podmetrics.Window{From: from, To: to})
	if err != nil {
		log.Warn("读事件 Pod 的内存曲线失败，上下文里写明", "pod", podKey, "err", err)
		out.failed = true
		return out
	}
	var pts []trendPoint
	for _, p := range view.Points {
		if at, perr := time.Parse(time.RFC3339, p.At); perr == nil {
			pts = append(pts, trendPoint{at, p.Max})
		}
		if p.MaxLimitRatio != nil && (out.maxRatio == nil || *p.MaxLimitRatio > *out.maxRatio) {
			r := *p.MaxLimitRatio
			out.maxRatio = &r
		}
	}
	if len(pts) == 0 {
		out.empty = true
		return out
	}
	sort.Slice(pts, func(i, j int) bool { return pts[i].at.Before(pts[j].at) })
	out.sum, out.limit = summarizeBytesTrend(pts), view.Limit
	return out
}

// collectResources 调查上下文的资源证据：时间段按这一轮的起点；同类 Pod 有没有开事件按这段时间开立的事件认（读不出时写不知道）
func (e *Enricher) collectResources(ctx context.Context, inc *database.AIOpsIncident, entities []*database.AIOpsIncidentEntity,
	timeline []*database.AIOpsIncidentTimeline, snap *cluster.ClusterSnapshot) *resourceEvidence {
	round, now := roundStart(inc, timeline), time.Now()
	in := resourceInput{clusterID: inc.ClusterID, entities: entities, round: round, now: now, snap: snap, podSeries: e.podSeries}
	if len(incidentPods(entities)) > 0 {
		list, err := e.incidentRepo.List(ctx, database.AIOpsIncidentQueryOpts{ClusterID: inc.ClusterID, From: round.Add(-peerIncidentLookback).UTC(), To: now.UTC(), Limit: 200})
		if err != nil {
			log.Warn("读这段时间的事件失败，同类 Pod 有没有开事件写不知道", "incident", inc.ID, "err", err)
			in.incidentsUnknown = true
		}
		in.incidents = excludeIncident(list, inc.ID)
	}
	return gatherResources(ctx, in)
}
