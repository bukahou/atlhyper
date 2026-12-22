// trace_topology.go 服务拓扑：节点与调用关系；没有对应服务端段的调用在 trace_caller_edges.go。

package query

import (
	"context"
	"fmt"
	"math"
	"sort"
	"time"

	"AtlHyper/common/logger"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/apm"
)

// GetTopology 获取服务拓扑图
func (r *traceRepository) GetTopology(ctx context.Context, since time.Duration, startTime, endTime string) (*apm.Topology, error) {
	sec := traceTimeSec(since, startTime, endTime)
	timeConds, timeArgs := traceTimeCondition("Timestamp", since, startTime, endTime)

	svcWhere := "SpanKind = " + apm.SQLSpanKindServer
	for _, c := range timeConds {
		svcWhere += " AND " + c
	}

	// 节点: 所有服务
	svcRows, err := r.client.Query(ctx, topologyNodesQuery(sec, svcWhere), timeArgs...)
	if err != nil {
		return nil, fmt.Errorf("topology nodes: %w", err)
	}
	defer svcRows.Close()

	skips := newScanSkips("GetTopology")
	defer skips.report()
	var nodes []apm.TopologyNode
	nodeSet := make(map[string]bool)
	// 各服务服务端 span 的时长之和（纳秒），算下游时间占比用
	ownNs := map[string]float64{}

	nodeRows := 0
	for svcRows.Next() {
		nodeRows++
		var name, ns, env string
		var rps, successRate, p95Ms, p99Ms, totalNs float64
		var qs []float64
		if err := svcRows.Scan(&name, &ns, &env, &rps, &successRate, &qs, &p95Ms, &p99Ms, &totalNs); err != nil {
			skips.add(err)
			continue
		}
		id := apm.ServiceNodeID(ns, name, env) // 没有命名空间的服务为空串（不再记成 default）
		nodeSet[id] = true
		ownNs[id] = totalNs
		node := apm.TopologyNode{
			Id:          id,
			Name:        name,
			Namespace:   ns,
			Environment: env,
			Type:        "service",
			RPS:         roundRPS(rps),
			SuccessRate: roundTo(successRate, 4),
			P95Ms:       roundTo(p95Ms, 2),
			P99Ms:       roundTo(p99Ms, 2),
			Status:      nodeStatus(successRate),
		}
		nodes = append(nodes, node)
	}

	if nodeRows >= maxTopologyNodes {
		logger.Warn("拓扑的服务节点到了行数上限，后面的没有取", "limit", maxTopologyNodes)
	}

	// 边: 跨服务调用（parent-child 关系）
	edgeTimeConds1, _ := traceTimeCondition("t1.Timestamp", since, startTime, endTime)
	edgeTimeConds2, _ := traceTimeCondition("t2.Timestamp", since, startTime, endTime)
	edgeWhere := "t1.ServiceName != t2.ServiceName"
	for _, c := range edgeTimeConds1 {
		edgeWhere += " AND " + c
	}
	for _, c := range edgeTimeConds2 {
		edgeWhere += " AND " + c
	}

	// 边查询需要 t1 和 t2 两组时间参数
	var edgeArgs []any
	edgeArgs = append(edgeArgs, timeArgs...)
	edgeArgs = append(edgeArgs, timeArgs...)

	edgeRows, err := r.client.Query(ctx, topologyEdgesQuery(edgeWhere), edgeArgs...)
	if err != nil {
		return nil, fmt.Errorf("拓扑边查询: %w", err)
	}
	defer edgeRows.Close()

	var edges []apm.TopologyEdge
	edgeRowCount := 0
	for edgeRows.Next() {
		edgeRowCount++
		var e apm.TopologyEdge
		var srcNs, srcName, srcEnv, dstNs, dstName, dstEnv string
		var childNs float64
		if err := edgeRows.Scan(&srcNs, &srcName, &srcEnv, &dstNs, &dstName, &dstEnv, &e.CallCount, &e.AvgMs, &e.P95Ms, &e.ErrorRate, &childNs); err != nil {
			skips.add(err)
			continue
		}
		source, target := apm.ServiceNodeID(srcNs, srcName, srcEnv), apm.ServiceNodeID(dstNs, dstName, dstEnv)
		if !nodeSet[source] || !nodeSet[target] {
			continue
		}
		e.Source = source
		e.Target = target
		e.RPS = roundRPS(float64(e.CallCount) / float64(sec))
		e.AvgMs = roundTo(e.AvgMs, 2)
		e.P95Ms = roundTo(e.P95Ms, 2)
		e.ErrorRate = roundTo(e.ErrorRate, 4)
		e.TimeSharePct = timeSharePct(childNs, ownNs[source])
		edges = append(edges, e)
	}
	if edgeRowCount >= maxTopologyEdges {
		logger.Warn("拓扑的服务之间的边到了行数上限，后面的没有取", "limit", maxTopologyEdges)
	}
	if edges == nil {
		edges = []apm.TopologyEdge{}
	}

	// 调用一侧的段（一次扫描）：数据库调用成数据库节点与服务 → 数据库的边，其余成调用一侧的边（CallerEdges）
	topo := &apm.Topology{CallerEdges: []apm.CallerEdge{}}
	clientRows, err := r.client.Query(ctx, topologyClientQuery(timeConds), timeArgs...)
	if err != nil {
		// 取不到时服务之间的图照样返回（只有被调方记的边、没有数据库节点），但要留痕；CallerSide 为 false
		skips.add(fmt.Errorf("拓扑调用一侧的查询: %w", err))
	} else {
		defer clientRows.Close()
		var rows []clientRow
		for clientRows.Next() {
			if len(rows) == maxCallerEdgeRows {
				topo.CallerEdgesTruncated = true
				break
			}
			var c clientRow
			if err := clientRows.Scan(&c.service, &c.ns, &c.env, &c.k8sNs, &c.dbSystem, &c.dbName, &c.peerService, &c.peerHost, &c.peerPort,
				&c.calls, &c.errAll, &c.failures, &c.p95Ms, &c.p99Ms, &c.durNs); err != nil {
				skips.add(err)
				continue
			}
			rows = append(rows, c)
		}
		if err := clientRows.Err(); err != nil {
			skips.add(fmt.Errorf("拓扑调用一侧的查询: %w", err))
		} else {
			topo.CallerSide, topo.CallerK8s = true, true
		}
		dbNodes, dbEdges, callerEdges := foldClientRows(rows, nodeSet, ownNs, sec)
		nodes = append(nodes, dbNodes...)
		edges = append(edges, dbEdges...)
		topo.CallerEdges = callerEdges
	}

	// 排序节点
	sort.Slice(nodes, func(i, j int) bool {
		return nodes[i].Name < nodes[j].Name
	})

	topo.Nodes, topo.Edges = nodes, edges
	return topo, nil
}

// topologyNodesQuery 拓扑的服务节点：服务端的段按命名空间、服务名、环境聚合
func topologyNodesQuery(sec int64, where string) string {
	return fmt.Sprintf(`
		SELECT ServiceName,
		       `+serviceNamespaceExpr("")+` AS ns,
		       `+envExpr("")+` AS env,
		       count() / %d AS rps,
		       1 - countIf(`+serverFailureCond()+`) / count() AS successRate,
		       quantiles(0.95, 0.99)(Duration) AS qs,
		       qs[1] / 1e6 AS p95Ms,
		       qs[2] / 1e6 AS p99Ms,
		       sum(Duration) AS totalNs
		FROM otel_traces
		WHERE %s
		GROUP BY ServiceName, ns, env
		LIMIT %d
	`, sec, where, maxTopologyNodes)
}

// topologyEdgesQuery 服务之间的边（被调方的视角）：父段 JOIN 子段，两端按命名空间、服务名、环境，数取子段
// （两端的 Id 由 apm.ServiceNodeID 在 Go 里拼，与节点同一拼法）
func topologyEdgesQuery(where string) string {
	return fmt.Sprintf(`
		SELECT `+serviceNamespaceExpr("t1")+` AS srcNs, t1.ServiceName AS srcName, `+envExpr("t1")+` AS srcEnv,
		       `+serviceNamespaceExpr("t2")+` AS dstNs, t2.ServiceName AS dstName, `+envExpr("t2")+` AS dstEnv,
		       count() AS callCount,
		       avg(t2.Duration) / 1e6 AS avgMs,
		       quantile(0.95)(t2.Duration) / 1e6 AS p95Ms,
		       countIf(t2.StatusCode = `+apm.SQLStatusCodeError+`) / count() AS errorRate,
		       sum(t2.Duration) AS childNs
		FROM otel_traces t1
		JOIN otel_traces t2 ON t1.SpanId = t2.ParentSpanId AND t1.TraceId = t2.TraceId
		WHERE %s
		GROUP BY srcNs, srcName, srcEnv, dstNs, dstName, dstEnv
		LIMIT %d
	`, where, maxTopologyEdges)
}

// 拓扑的服务节点、被调方记的边一次最多读多少行（远多于正常集群；到了上限记一条告警）
const (
	maxTopologyNodes = 5000
	maxTopologyEdges = 20000
)

// timeSharePct 下游时长之和占调用方服务端时长之和的百分比（0–100，保留一位小数）；调用方没有服务端时长时为 0
func timeSharePct(childNs, ownNs float64) float64 {
	if ownNs <= 0 {
		return 0
	}
	return roundTo(math.Min(100, childNs/ownNs*100), 1)
}

// nodeStatus 根据成功率判断节点健康状态
func nodeStatus(successRate float64) model_v3.HealthStatus {
	switch {
	case successRate < 0.95:
		return model_v3.HealthStatusCritical
	case successRate < 0.99:
		return model_v3.HealthStatusWarning
	default:
		return model_v3.HealthStatusHealthy
	}
}
