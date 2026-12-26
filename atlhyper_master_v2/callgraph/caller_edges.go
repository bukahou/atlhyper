package callgraph

import (
	"math"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/serviceresolve"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// callerAgg 调用方对一个已认出的服务的各组之和
type callerAgg struct {
	srcNs, srcName, srcEnv, dstNs, dstName, dstEnv string
	calls, errors                                  int64
	rps, durNs, share, p95, slowest                float64
}

func (c *callerAgg) edge() Edge {
	e := Edge{
		Source: apm.ServiceNodeID(c.srcNs, c.srcName, c.srcEnv), Target: apm.ServiceNodeID(c.dstNs, c.dstName, c.dstEnv),
		SourceNamespace: c.srcNs, SourceName: c.srcName, TargetNamespace: c.dstNs, TargetName: c.dstName,
		SourceEnv: c.srcEnv, TargetEnv: c.dstEnv,
		Kind: KindService, Calls: c.calls, RPS: round(c.rps, 3), P95Ms: c.p95, MaxMs: c.slowest,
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
		a.slowest = math.Max(a.slowest, r.MaxMs)
		a.p95 = math.Max(a.p95, r.P95Ms) // 分位数没法合并，几种写法时取最大的（偏保守）
	}
	return order, peers
}
