// Package callgraph 服务之间的一条调用边只在这里合成：调用方记的出站段（Agent 的 Topology.CallerEdges）为准，
// 对端按快照解析成服务（serviceresolve.Resolver.ResolvePeer）；被调方自己记的（父段 JOIN 子段的边）另带一份作对照，
// 两边对不上时给说法码。旧版 Agent 没有调用一侧的聚合时退回被调方的数并标依据。
// 服务详情的「它调用谁 / 谁调用它」、依赖图、AIOps 的依赖图、故障链的依赖行都读这一处
package callgraph

import (
	"math"
	"sort"
	"strings"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/serviceresolve"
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
	// Source 调用方的节点 Id（apm.ServiceNodeID：没有环境时就是「命名空间/服务名」）；Target 被调方同一拼法，数据库为「种类:库名」
	Source, Target              string
	SourceNamespace, SourceName string
	// TargetNamespace 数据库为空串；TargetName 数据库为 Target
	TargetNamespace, TargetName string
	// SourceEnv / TargetEnv 两端的环境（空 = 未标环境或认不准）
	SourceEnv, TargetEnv string
	Kind                 string // KindService / KindDatabase
	Calls                int64
	RPS, AvgMs, P95Ms    float64
	ErrorRate            float64 // 0–1
	TimeSharePct         float64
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
	nameOf := func(id string) (string, string, string) {
		if n, ok := nodes[id]; ok && n.Name != "" {
			return n.Namespace, n.Name, n.Environment
		}
		ns, seg, _ := strings.Cut(id, "/")
		name, env := apm.DecodeServiceName(seg)
		return ns, name, env
	}

	// 被调方的视角（父段 JOIN 子段）；服务调数据库的边本来就是调用一侧的段
	joins := map[[2]string]apm.TopologyEdge{}
	var joinOrder [][2]string
	for _, e := range topo.Edges {
		if n, ok := nodes[e.Target]; ok && n.Type == KindDatabase {
			srcNs, srcName, srcEnv := nameOf(e.Source)
			g.Edges = append(g.Edges, Edge{
				Source: e.Source, Target: e.Target, SourceNamespace: srcNs, SourceName: srcName, SourceEnv: srcEnv, TargetName: e.Target, Kind: KindDatabase,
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
		callers, unresolvedPeers := mergeCallerEdges(snap, topo.CallerEdges, topo.CallerK8s, g.Unresolved)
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
			} else if snap != nil && serviceresolve.Of(snap).SeenInTraces(e.TargetNamespace, e.TargetName) {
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
		srcNs, srcName, srcEnv := nameOf(j.Source)
		dstNs, dstName, dstEnv := nameOf(j.Target)
		g.Edges = append(g.Edges, Edge{
			Source: j.Source, Target: j.Target, SourceNamespace: srcNs, SourceName: srcName, TargetNamespace: dstNs, TargetName: dstName,
			SourceEnv: srcEnv, TargetEnv: dstEnv,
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

// MismatchOf 调用方与被调方的记录对不上时的说法码（门槛见 model.CallFailing 与 model.CallMismatchRatio）：
// 调用方失败够多且占比也够（几万次里零星几次不算）、被调方自己记的失败不到一半时，被调方记到的次数不到一半 ⇒ 请求可能没到被调方，否则 ⇒ 回包可能没回来。
// 没有可对照的被调方记录时为空串
func MismatchOf(callerCalls, callerErrors int64, callee *CalleeRecord) string {
	if callee == nil || callerCalls <= 0 || !model.CallFailing(callerErrors, float64(callerErrors)/float64(callerCalls)) {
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

// Failures 失败的次数（次数 × 错误率，四舍五入）
func (e Edge) Failures() int64 {
	return int64(math.Round(float64(e.Calls) * e.ErrorRate))
}

// Tone 这条调用的色调（故障链依赖行的错误率、依赖图的线）：失败够多（model.CallFailing）⇒ 注意；
// 失败够多、两边又对不上 ⇒ 出问题；其余正常
func (e Edge) Tone() model.Tone {
	switch {
	case e.Mismatch != "":
		return model.ToneCrit
	case model.CallFailing(e.Failures(), e.ErrorRate):
		return model.ToneWarn
	}
	return model.ToneOK
}

// callerAgg 调用方对一个已认出的服务的各组之和
type callerAgg struct {
	srcNs, srcName, srcEnv, dstNs, dstName, dstEnv string
	calls, errors                                  int64
	rps, durNs, share, p95                         float64
}

func (c *callerAgg) edge() Edge {
	e := Edge{
		Source: apm.ServiceNodeID(c.srcNs, c.srcName, c.srcEnv), Target: apm.ServiceNodeID(c.dstNs, c.dstName, c.dstEnv),
		SourceNamespace: c.srcNs, SourceName: c.srcName, TargetNamespace: c.dstNs, TargetName: c.dstName,
		SourceEnv: c.srcEnv, TargetEnv: c.dstEnv,
		Kind: KindService, Calls: c.calls, RPS: round(c.rps, 3), P95Ms: c.p95,
		TimeSharePct: round(math.Min(100, c.share), 1), Basis: model.CallBasisCaller,
	}
	if c.calls > 0 {
		e.ErrorRate = round(float64(c.errors)/float64(c.calls), 4)
		e.AvgMs = round(c.durNs/float64(c.calls)/1e6, 2)
	}
	return e
}

// PeerCallerOf 调用一侧的一组是谁发的：callerK8s 为 false（旧版 Agent 没带调用方的 K8s 命名空间）时按服务命名空间算，与以前一样
func PeerCallerOf(namespace, k8sNamespace string, callerK8s bool) serviceresolve.PeerCaller {
	if !callerK8s {
		k8sNamespace = namespace
	}
	return serviceresolve.PeerCaller{Namespace: namespace, K8sNamespace: k8sNamespace}
}

// mergeCallerEdges 各组的对端解析成服务后按（调用方、被调方）合并；认不出的计进 unresolved（次数、失败），
// 并返回各调用方认不出的不同对端
func mergeCallerEdges(snap *cluster.ClusterSnapshot, rows []apm.CallerEdge, callerK8s bool, unresolved map[string]Unresolved) ([]*callerAgg, map[string]map[string]bool) {
	byKey := map[[2]string]*callerAgg{}
	var order []*callerAgg
	peers, resolver := map[string]map[string]bool{}, serviceresolve.Of(snap).ForMany()
	for _, r := range rows {
		src := apm.ServiceNodeID(r.Namespace, r.Service, r.Environment)
		var peer serviceresolve.PeerTarget
		ok := false
		if snap != nil {
			peer, ok = resolver.ResolvePeer(PeerCallerOf(r.Namespace, r.K8sNamespace, callerK8s), r.PeerService, r.PeerHost)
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
		if peer.Namespace == r.Namespace && peer.Name == r.Service && (peer.Env == "" || peer.Env == r.Environment) {
			continue // 调自己（经 Service 绕回来的）不算服务之间的边
		}
		k := [2]string{src, apm.ServiceNodeID(peer.Namespace, peer.Name, peer.Env)}
		a := byKey[k]
		if a == nil {
			a = &callerAgg{srcNs: r.Namespace, srcName: r.Service, srcEnv: r.Environment, dstNs: peer.Namespace, dstName: peer.Name, dstEnv: peer.Env}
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

// Series 一段时间里按格的调用边（故障链依赖行的历史）：调用一侧的各组按对端解析成服务后按（调用方、被调方）合并
// （每格次数、失败相加，P95 取最大），被调方 JOIN 出来的同一条边不再另列；其余（只有被调方记的、数据库）照旧。
// 认不出的对端不成边。s 为 nil 时为 nil
func Series(snap *cluster.ClusterSnapshot, s *apm.EdgeSeries) []apm.EdgeTimeSeries {
	if s == nil {
		return nil
	}
	merged, resolver := map[[2]string]*apm.EdgeTimeSeries{}, serviceresolve.Of(snap).ForMany()
	var order [][2]string
	if s.CallerSide && snap != nil {
		for _, c := range s.Callers {
			peer, ok := resolver.ResolvePeer(PeerCallerOf(c.Namespace, c.K8sNamespace, s.CallerK8s), c.PeerService, c.PeerHost)
			if !ok || (peer.Namespace == c.Namespace && peer.Name == c.Service && (peer.Env == "" || peer.Env == c.Environment)) {
				continue
			}
			k := [2]string{apm.ServiceNodeID(c.Namespace, c.Service, c.Environment), apm.ServiceNodeID(peer.Namespace, peer.Name, peer.Env)}
			e := merged[k]
			if e == nil {
				e = &apm.EdgeTimeSeries{Source: k[0], Target: k[1], Kind: KindService}
				merged[k] = e
				order = append(order, k)
			}
			e.Calls += c.Calls
			e.Points = mergePoints(e.Points, c.Points)
		}
	}
	out := make([]apm.EdgeTimeSeries, 0, len(s.Edges)+len(order))
	for _, e := range s.Edges {
		if _, ok := merged[[2]string{e.Source, e.Target}]; ok && e.Kind != KindDatabase {
			continue
		}
		out = append(out, e)
	}
	for _, k := range order {
		out = append(out, *merged[k])
	}
	return out
}

// mergePoints 两组按格的点合并：同一格次数、失败相加，P95 取最大；按时刻排
func mergePoints(a, b []apm.EdgePoint) []apm.EdgePoint {
	idx := make(map[int64]int, len(a))
	for i, p := range a {
		idx[p.At.UnixNano()] = i
	}
	for _, p := range b {
		if i, ok := idx[p.At.UnixNano()]; ok {
			a[i].Calls += p.Calls
			a[i].Errors += p.Errors
			a[i].P95Ms = math.Max(a[i].P95Ms, p.P95Ms)
			continue
		}
		idx[p.At.UnixNano()] = len(a)
		a = append(a, p)
	}
	sort.Slice(a, func(i, j int) bool { return a[i].At.Before(a[j].At) })
	return a
}
