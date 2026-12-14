// Package callgraph 服务之间的一条调用边只在这里合成：调用方记的出站段（Agent 的 Topology.CallerEdges）为准，
// 对端按快照解析成服务（cluster.ClusterSnapshot.ResolvePeer）；被调方自己记的（父段 JOIN 子段的边）另带一份作对照，
// 两边对不上时给说法码。旧版 Agent 没有调用一侧的聚合时退回被调方的数并标依据。
// 服务详情的「它调用谁 / 谁调用它」、依赖图、AIOps 的依赖图、故障链的依赖行都读这一处
package callgraph

import (
	"math"
	"sort"
	"strings"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// 边的种类
const (
	KindService  = "service"
	KindDatabase = "database"
)

// CalleeRecord 被调方自己记到的这条调用（JOIN 出来的边）。Calls 为 0：被调方有链路数据，但这段时间一次都没记到
type CalleeRecord struct {
	Calls     int64
	ErrorRate float64 // 0–1
	P95Ms     float64
}

// Edge 合成后的一条调用边
type Edge struct {
	// Source 调用方「命名空间/服务名」；Target 被调方「命名空间/服务名」，数据库为「种类:库名」
	Source, Target              string
	SourceNamespace, SourceName string
	// TargetNamespace 数据库为空串；TargetName 数据库为 Target
	TargetNamespace, TargetName string
	Kind                        string // KindService / KindDatabase
	Calls                       int64
	RPS, AvgMs, P95Ms           float64
	ErrorRate                   float64 // 0–1
	TimeSharePct                float64
	// Basis model.CallBasisCaller / model.CallBasisCallee
	Basis string
	// Callee 被调方自己记的，作对照；Basis 为 callee、数据库、被调方没有链路数据时为 nil
	Callee *CalleeRecord
	// Mismatch 两边对不上时的说法码（model.CallMismatch*）
	Mismatch string
}

// Unresolved 一个调用方调的、认不出是哪个服务的对端：几个不同的对端（按主机，没有主机按 peer.service）、共几次、失败几次
type Unresolved struct {
	Peers  int
	Calls  int64
	Errors int64
}

// Graph 一份拓扑合成后的调用边
type Graph struct {
	Edges []Edge
	// Unresolved 调用方「命名空间/服务名」→ 它调的认不出的对端
	Unresolved map[string]Unresolved
	// CallerSide 这份拓扑带了调用一侧的聚合（新版 Agent 且查询成功）
	CallerSide bool
	// Truncated 调用一侧的聚合到了行数上限
	Truncated bool
}

// Build 合成调用边。topo 为 nil 时返回空图；snap 用来解析对端（为 nil 时调用一侧的对端都认不出）
func Build(snap *cluster.ClusterSnapshot, topo *apm.Topology) *Graph {
	g := &Graph{Edges: []Edge{}, Unresolved: map[string]Unresolved{}}
	if topo == nil {
		return g
	}
	g.CallerSide, g.Truncated = topo.CallerSide, topo.CallerEdgesTruncated
	nodes := make(map[string]apm.TopologyNode, len(topo.Nodes))
	for _, n := range topo.Nodes {
		nodes[n.Id] = n
	}
	nameOf := func(id string) (string, string) {
		if n, ok := nodes[id]; ok && n.Name != "" {
			return n.Namespace, n.Name
		}
		ns, name, _ := strings.Cut(id, "/")
		return ns, name
	}

	// 被调方的视角（父段 JOIN 子段）；服务调数据库的边本来就是调用一侧的段
	joins := map[[2]string]apm.TopologyEdge{}
	var joinOrder [][2]string
	for _, e := range topo.Edges {
		if n, ok := nodes[e.Target]; ok && n.Type == KindDatabase {
			srcNs, srcName := nameOf(e.Source)
			g.Edges = append(g.Edges, Edge{
				Source: e.Source, Target: e.Target, SourceNamespace: srcNs, SourceName: srcName, TargetName: e.Target, Kind: KindDatabase,
				Calls: e.CallCount, RPS: e.RPS, AvgMs: e.AvgMs, P95Ms: e.P95Ms, ErrorRate: e.ErrorRate, TimeSharePct: e.TimeSharePct,
				Basis: model.CallBasisCaller,
			})
			continue
		}
		k := [2]string{e.Source, e.Target}
		if _, ok := joins[k]; !ok {
			joinOrder = append(joinOrder, k)
		}
		joins[k] = e
	}

	// 调用方的视角：对端解析成服务，几种写法指向同一个服务的合并
	if topo.CallerSide {
		callers, unresolvedPeers := mergeCallerEdges(snap, topo.CallerEdges, g.Unresolved)
		for src, peers := range unresolvedPeers {
			u := g.Unresolved[src]
			u.Peers = len(peers)
			g.Unresolved[src] = u
		}
		for _, c := range callers {
			e := c.edge()
			if j, ok := joins[[2]string{e.Source, e.Target}]; ok {
				e.Callee = &CalleeRecord{Calls: j.CallCount, ErrorRate: j.ErrorRate, P95Ms: j.P95Ms}
				delete(joins, [2]string{e.Source, e.Target})
			} else if snap != nil && snap.SeenInTraces(e.TargetNamespace, e.TargetName) {
				e.Callee = &CalleeRecord{}
			}
			e.Mismatch = MismatchOf(e.Calls, c.errors, e.Callee)
			g.Edges = append(g.Edges, e)
		}
	}

	// 只有被调方记的（旧版 Agent，或调用方没有带对端的出站段）
	for _, k := range joinOrder {
		j, ok := joins[k]
		if !ok {
			continue
		}
		srcNs, srcName := nameOf(j.Source)
		dstNs, dstName := nameOf(j.Target)
		g.Edges = append(g.Edges, Edge{
			Source: j.Source, Target: j.Target, SourceNamespace: srcNs, SourceName: srcName, TargetNamespace: dstNs, TargetName: dstName,
			Kind: KindService, Calls: j.CallCount, RPS: j.RPS, AvgMs: j.AvgMs, P95Ms: j.P95Ms, ErrorRate: j.ErrorRate, TimeSharePct: j.TimeSharePct,
			Basis: model.CallBasisCallee,
		})
	}
	sort.SliceStable(g.Edges, func(i, k int) bool {
		if g.Edges[i].Source != g.Edges[k].Source {
			return g.Edges[i].Source < g.Edges[k].Source
		}
		return g.Edges[i].Target < g.Edges[k].Target
	})
	return g
}

// MismatchOf 调用方与被调方的记录对不上时的说法码（门槛见 model.CallMismatch*）：
// 调用方失败够多、被调方自己记的失败不到一半时，被调方记到的次数不到一半 ⇒ 请求可能没到被调方，否则 ⇒ 回包可能没回来。
// 没有可对照的被调方记录时为空串
func MismatchOf(callerCalls, callerErrors int64, callee *CalleeRecord) string {
	if callee == nil || callerErrors < model.CallMismatchMinFailures {
		return ""
	}
	if callee.ErrorRate*float64(callee.Calls) >= float64(callerErrors)*model.CallMismatchRatio {
		return ""
	}
	if float64(callee.Calls) <= float64(callerCalls)*model.CallMismatchRatio {
		return model.CallMismatchNotReached
	}
	return model.CallMismatchResponseLost
}

// callerAgg 调用方对一个已认出的服务的各组之和
type callerAgg struct {
	srcNs, srcName, dstNs, dstName string
	calls, errors                  int64
	rps, durNs, share, p95         float64
}

func (c *callerAgg) edge() Edge {
	e := Edge{
		Source: c.srcNs + "/" + c.srcName, Target: c.dstNs + "/" + c.dstName,
		SourceNamespace: c.srcNs, SourceName: c.srcName, TargetNamespace: c.dstNs, TargetName: c.dstName,
		Kind: KindService, Calls: c.calls, RPS: round(c.rps, 3), P95Ms: c.p95,
		TimeSharePct: round(math.Min(100, c.share), 1), Basis: model.CallBasisCaller,
	}
	if c.calls > 0 {
		e.ErrorRate = round(float64(c.errors)/float64(c.calls), 4)
		e.AvgMs = round(c.durNs/float64(c.calls)/1e6, 2)
	}
	return e
}

// mergeCallerEdges 各组的对端解析成服务后按（调用方、被调方）合并；认不出的计进 unresolved（次数、失败），
// 并返回各调用方认不出的不同对端
func mergeCallerEdges(snap *cluster.ClusterSnapshot, rows []apm.CallerEdge, unresolved map[string]Unresolved) ([]*callerAgg, map[string]map[string]bool) {
	byKey := map[[2]string]*callerAgg{}
	var order []*callerAgg
	peers := map[string]map[string]bool{}
	for _, r := range rows {
		src := r.Namespace + "/" + r.Service
		var ns, name string
		ok := false
		if snap != nil {
			ns, name, ok = snap.ResolvePeer(r.Namespace, r.PeerService, r.PeerHost)
		}
		if !ok {
			u := unresolved[src]
			u.Calls += r.Calls
			u.Errors += r.Errors
			unresolved[src] = u
			if peers[src] == nil {
				peers[src] = map[string]bool{}
			}
			peers[src][peerLabel(r)] = true
			continue
		}
		if ns == r.Namespace && name == r.Service {
			continue // 调自己（经 Service 绕回来的）不算服务之间的边
		}
		k := [2]string{src, ns + "/" + name}
		a := byKey[k]
		if a == nil {
			a = &callerAgg{srcNs: r.Namespace, srcName: r.Service, dstNs: ns, dstName: name}
			byKey[k] = a
			order = append(order, a)
		}
		a.calls += r.Calls
		a.errors += r.Errors
		a.rps += r.RPS
		a.durNs += r.DurationNs
		a.share += r.TimeSharePct
		a.p95 = math.Max(a.p95, r.P95Ms) // 分位数没法合并，几种写法时取最大的（偏保守）
	}
	return order, peers
}

// peerLabel 数「几个不同的对端」用：主机（不分端口、大小写），没有主机时用 peer.service
func peerLabel(r apm.CallerEdge) string {
	if r.PeerHost != "" {
		return "host:" + strings.ToLower(r.PeerHost)
	}
	return "service:" + r.PeerService
}

func round(v float64, decimals int) float64 {
	p := math.Pow(10, float64(decimals))
	return math.Round(v*p) / p
}
