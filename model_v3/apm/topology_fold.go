// topology_fold.go 拓扑的节点与边怎么从统计里得出：Agent 现查与主控按整点合出来的用同一套。

package apm

import (
	"math"

	model_v3 "AtlHyper/model_v3"
)

// NodeStatusOf 根据成功率判断拓扑节点的健康状态
func NodeStatusOf(successRate float64) model_v3.HealthStatus {
	switch {
	case successRate < 0.95:
		return model_v3.HealthStatusCritical
	case successRate < 0.99:
		return model_v3.HealthStatusWarning
	default:
		return model_v3.HealthStatusHealthy
	}
}

// TimeSharePct 下游时长之和占调用方服务端时长之和的百分比（0–100，保留一位小数）；调用方没有服务端时长时为 0
func TimeSharePct(childNs, ownNs float64) float64 {
	if ownNs <= 0 {
		return 0
	}
	return RoundTo(math.Min(100, childNs/ownNs*100), 1)
}

// ServiceTopologyNode 拓扑里一个服务的节点（数还没舍入）
func ServiceTopologyNode(ref ServiceRef, rps, successRate, p95Ms, p99Ms float64) TopologyNode {
	return TopologyNode{
		Id: ServiceNodeID(ref.Namespace, ref.Name, ref.Environment), Name: ref.Name, Namespace: ref.Namespace, Environment: ref.Environment, Type: "service",
		RPS: RoundRPS(rps), SuccessRate: RoundTo(successRate, 4), P95Ms: RoundTo(p95Ms, 2), P99Ms: RoundTo(p99Ms, 2), Status: NodeStatusOf(successRate),
	}
}

// ClientCallKey 调用一侧的段按什么分组：调用方，与对端（数据库的种类与库名，或 peer.service、主机、端口；两组只有一组有值）
type ClientCallKey struct {
	Service      string `json:"name"`
	Namespace    string `json:"ns,omitempty"`
	Environment  string `json:"env,omitempty"`
	K8sNamespace string `json:"kns,omitempty"`
	DBSystem     string `json:"db,omitempty"`
	DBName       string `json:"dbn,omitempty"`
	PeerService  string `json:"ps,omitempty"`
	PeerHost     string `json:"ph,omitempty"`
	PeerPort     string `json:"pp,omitempty"`
}

// ClientCallGroup 调用一侧的一组的统计
type ClientCallGroup struct {
	ClientCallKey
	Calls        int64
	ErrorSpans   int64 // 标了出错的段（数据库的错误率按它）
	Failures     int64 // 其中不算调用方的问题的（与服务的错误率同一条规则）
	P95Ms, P99Ms float64
	MaxMs        float64 // 最慢的一次；由存下的小时合成的没有（0）
	DurationNs   float64 // 时长之和
	Estimated    float64 // 按采样的比例估计一共几个；没有采样时与 Calls 一样，或为 0
}

// FoldClientCalls 调用一侧的各组 → 数据库节点（一个库一个，取调用最多的那组的数）、服务 → 数据库的边（调用方是拓扑里的服务时）、调用一侧的边。
// groups 按调用次数从多到少；ownNs 是各服务服务端段的时长之和（时间占比的分母），sec 是时间窗的秒数
func FoldClientCalls(groups []ClientCallGroup, services map[string]bool, ownNs map[string]float64, sec int64) (dbNodes []TopologyNode, dbEdges []TopologyEdge, callerEdges []CallerEdge) {
	callerEdges = []CallerEdge{}
	dbNodeSet := map[string]bool{}
	for _, c := range groups {
		if c.Calls == 0 {
			continue
		}
		rps := RoundRPS(max(float64(c.Calls), c.Estimated) / float64(sec))
		svcID := ServiceNodeID(c.Namespace, c.Service, c.Environment)
		if c.DBSystem == "" {
			callerEdges = append(callerEdges, CallerEdge{
				Namespace: c.Namespace, Service: c.Service, Environment: c.Environment, K8sNamespace: c.K8sNamespace,
				PeerService: c.PeerService, PeerHost: c.PeerHost, PeerPort: c.PeerPort,
				Calls: c.Calls, Errors: c.Failures, RPS: rps, P95Ms: RoundTo(c.P95Ms, 2), MaxMs: RoundTo(c.MaxMs, 2), DurationNs: c.DurationNs,
				TimeSharePct: TimeSharePct(c.DurationNs, ownNs[svcID]),
			})
			continue
		}
		errorRate := float64(c.ErrorSpans) / float64(c.Calls)
		dbID := DatabaseNodeID(c.DBSystem, c.DBName)
		if !dbNodeSet[dbID] {
			dbNodeSet[dbID] = true
			successRate := 1 - errorRate
			dbNodes = append(dbNodes, TopologyNode{
				Id: dbID, Name: DatabaseNodeName(c.DBSystem, c.DBName), Type: "database", RPS: rps,
				SuccessRate: RoundTo(successRate, 4), P95Ms: RoundTo(c.P95Ms, 2), P99Ms: RoundTo(c.P99Ms, 2), Status: NodeStatusOf(successRate),
			})
		}
		if services[svcID] {
			dbEdges = append(dbEdges, TopologyEdge{
				Source: svcID, Target: dbID, CallCount: c.Calls, RPS: rps,
				AvgMs: RoundTo(c.DurationNs/float64(c.Calls)/1e6, 2), P95Ms: RoundTo(c.P95Ms, 2), MaxMs: RoundTo(c.MaxMs, 2), ErrorRate: RoundTo(errorRate, 4),
				TimeSharePct: TimeSharePct(c.DurationNs, ownNs[svcID]),
			})
		}
	}
	return dbNodes, dbEdges, callerEdges
}
