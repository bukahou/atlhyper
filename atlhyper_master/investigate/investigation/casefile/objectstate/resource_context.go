// 调查上下文：事件对象所在节点在这一轮起点前后的资源走势、事件 Pod 自己的内存曲线
//
// 节点数据先取快照里 Agent 预聚合的每分钟一点（最近约 1 小时），盖不住的那一段经 Agent 查节点历史（resource_node_history.go）；
// Pod 的内存曲线经 Agent 取 kubelet 统计
// （与事件页 Pod 一环同一个出处，有短缓存）。数从这里算好（起止、最低 / 最高、走势），模型直接引用；
// 拿不到的写明拿不到 —— 模型曾只凭节点风险分是 0 就写「不是节点层面的问题」，也曾把没画出来的内存曲线当成查过了
package objectstate

import (
	"context"
	"sort"
	"time"

	"AtlHyper/atlhyper_master/intake/podmetrics"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/cluster"
	"AtlHyper/model/metrics"
)

const (
	// 看这一轮起点前后多久（终点不晚于现在）：节点往前看 nodeLookBefore，Pod 的内存曲线前后各 30 分钟
	resourceLookBefore = 30 * time.Minute
	resourceLookAfter  = 30 * time.Minute
	nodeLookBefore     = 2 * time.Hour
	maxResourceNodes   = 3 // 最多看几台节点
	maxResourcePods    = 2 // 最多读几个事件 Pod 的内存曲线（每个一次 Agent 查询）
	podSeriesTimeout   = 10 * time.Second
)

// PodSeriesReader Pod 的资源曲线（podmetrics.Service 满足）
type PodSeriesReader interface {
	PodSeries(ctx context.Context, clusterID, namespace, pod, metric string, w podmetrics.Window) (*model.PodSeriesView, error)
}

// resourceInput 收集资源证据要的东西
type resourceInput struct {
	clusterID string
	entities  []*database.AIOpsIncidentEntity
	round     time.Time // 这一轮的起点
	recurred  bool      // 这一轮是复发后另起的（不是从事件开始算的）
	now       time.Time
	snap      *cluster.ClusterSnapshot
	podSeries PodSeriesReader // nil = 没接上
	// nodeHistory 经 Agent 的节点历史（快照盖不住时查）；nil = 没接上
	nodeHistory AgentQuerySource
	// incidents 这段时间开立的事件（认同类 Pod 有没有开事件）；incidentsUnknown = 读不出，incidentsCut = 太多没看完（都不说「没有事件」）
	incidents        []*database.AIOpsIncident
	incidentsUnknown bool
	incidentsCut     bool
}

// ResourceEvidence 资源证据（时间是原值，渲染时换时区）：节点看 [nodeFrom, to]，Pod 的内存曲线看 [from, to]
type ResourceEvidence struct {
	nodeFrom time.Time
	from, to time.Time
	nodes    []nodeResource
	pods     []podMemory
	peers    *peerEvidence
	snap     *cluster.ClusterSnapshot // 渲染时看各节点的网卡断过没有（resource_nic.go）
}

type nodeResource struct {
	node    string   // 空 = 认不出节点
	pods    []string // 在这台节点上的事件 Pod（实体键）
	missing string   // 拿不到的原因；空 = 有数据
	// 收集中的点（按时间排好；快照的与节点历史的合在一起），summarize 之后算成 memAvail / cpu
	memPts, cpuPts []trendPoint
	// gapUntil 快照盖不住的那一段是 [时间段起点, gapUntil)；零 = 快照盖得住
	gapUntil time.Time
	// snapNote 快照为什么一点都没有（没有快照、没有这台节点的指标、这段时间已不在快照里）
	snapNote string
	// historyUntil 这个时刻之前的点来自节点历史（historyStep 一点）；零 = 没用节点历史
	historyUntil time.Time
	historyStep  time.Duration
	historyAll   bool // 这一段的点全部来自节点历史（快照里一点都没有）
	// gapNote 盖不住的那一段为什么还是拿不到（没接上、太早、查失败 / 超时、没有数据）；空 = 已由节点历史补上
	gapNote    string
	memAvail   trendSummary // 可用内存百分比
	cpu        trendSummary
	totalBytes int64
	// programs 起点前后几分钟谁在用；nil = 没有问（没接上、认不出节点）
	programs *nodePrograms
	// nics 这台节点的网卡（断过没有）；nil = 没读到
	nics []metrics.NodeNetwork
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
func gatherResources(ctx context.Context, in resourceInput) *ResourceEvidence {
	ev := &ResourceEvidence{nodeFrom: in.round.Add(-nodeLookBefore), from: in.round.Add(-resourceLookBefore), to: in.round.Add(resourceLookAfter), snap: in.snap}
	if ev.to.After(in.now) {
		ev.to = in.now
	}
	pods := incidentPods(in.entities)
	ev.nodes = nodeResources(in.snap, in.entities, pods, ev.nodeFrom, ev.to)
	fillFromNodeHistory(ctx, in.nodeHistory, in.clusterID, ev.nodes, ev.nodeFrom, ev.to, in.now)
	fillPrograms(ctx, in.nodeHistory, in.clusterID, ev.nodes, in.round, in.now)
	for i := range ev.nodes {
		ev.nodes[i].summarize()
	}
	for i, key := range pods {
		if i == maxResourcePods {
			break
		}
		ev.pods = append(ev.pods, readPodMemory(ctx, in.podSeries, in.clusterID, key, ev.from, ev.to))
	}
	ev.peers = collectPeers(in.snap, pods, in.incidents)
	if ev.peers != nil {
		ev.peers.incidentsUnknown, ev.peers.incidentsCut = in.incidentsUnknown, in.incidentsCut
		ev.peers.round = incidentRound{Start: in.round, recurred: in.recurred}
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
		r.nics = snap.NodeNetworks(node)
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

// CollectResources 调查上下文的资源证据：时间段按这一轮的起点；同类 Pod 有没有开事件按这段时间开立的事件认（读不出时写不知道，没看完时写明只看了最近几起）
func CollectResources(ctx context.Context, src ResourceSources, inc *database.AIOpsIncident, entities []*database.AIOpsIncidentEntity,
	timeline []*database.AIOpsIncidentTimeline, snap *cluster.ClusterSnapshot) *ResourceEvidence {
	r, now := RoundOf(inc, timeline), time.Now()
	round := r.Start
	in := resourceInput{clusterID: inc.ClusterID, entities: entities, round: round, recurred: r.recurred, now: now, snap: snap, podSeries: src.PodSeries, nodeHistory: src.NodeHistory}
	if len(incidentPods(entities)) > 0 {
		list, err := src.IncidentRepo.List(ctx, database.AIOpsIncidentQueryOpts{ClusterID: inc.ClusterID, From: round.Add(-peerIncidentLookback).UTC(), To: now.UTC(),
			Limit: maxPeerIncidents + 1}) // 多要一起：认得出有没有看完
		if err != nil {
			log.Warn("读这段时间的事件失败，同类 Pod 有没有开事件写不知道", "incident", inc.ID, "err", err)
			in.incidentsUnknown = true
		}
		if len(list) > maxPeerIncidents {
			list, in.incidentsCut = list[:maxPeerIncidents], true
		}
		in.incidents = ExcludeIncident(list, inc.ID)
	}
	return gatherResources(ctx, in)
}

// ExcludeIncident 从历史列表中去掉当前事件本身（按根因实体查询会把它自己查出来）
func ExcludeIncident(list []*database.AIOpsIncident, id string) []*database.AIOpsIncident {
	out := make([]*database.AIOpsIncident, 0, len(list))
	for _, inc := range list {
		if inc.ID != id {
			out = append(out, inc)
		}
	}
	return out
}
