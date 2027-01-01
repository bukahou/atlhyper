// trace_topology.go 服务拓扑：节点与调用关系；没有对应服务端段的调用在 trace_caller_edges.go。

package query

import (
	"context"
	"fmt"
	"sort"
	"time"

	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/common/logger"
	"AtlHyper/model/apm"
)

// GetTopology 获取服务拓扑图
func (r *traceRepository) GetTopology(ctx context.Context, since time.Duration, startTime, endTime string) (*apm.Topology, error) {
	return r.topology(ctx, since, startTime, endTime, false)
}

// GetTopologyByMinute 同几条查询；调用一侧的那条另带每一分钟自己的数，调用最多的 apm.MaxMinuteCalls 组带
func (r *traceRepository) GetTopologyByMinute(ctx context.Context, since time.Duration) (*apm.Topology, error) {
	return r.topology(ctx, since, "", "", true)
}

func (r *traceRepository) topology(ctx context.Context, since time.Duration, startTime, endTime string, byMinute bool) (*apm.Topology, error) {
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

	skips := sqlpart.NewScanSkips("GetTopology")
	defer skips.Report()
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
			skips.Add(err)
			continue
		}
		id := apm.ServiceNodeID(ns, name, env) // 没有命名空间的服务为空串（不再记成 default）
		nodeSet[id] = true
		ownNs[id] = totalNs
		nodes = append(nodes, apm.ServiceTopologyNode(apm.ServiceRef{Namespace: ns, Name: name, Environment: env}, rps, successRate, p95Ms, p99Ms))
	}

	if nodeRows >= maxTopologyNodes {
		logger.Warn("拓扑的服务节点到了行数上限，后面的没有取", "limit", maxTopologyNodes)
	}

	// 边: 跨服务调用（parent-child 关系）
	edgeTimeConds1, _ := traceTimeCondition("t1.Timestamp", since, startTime, endTime)
	edgeTimeConds2, _ := traceTimeCondition("t2.Timestamp", since, startTime, endTime)
	edgeWhere := betweenServices("t1", "t2")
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
		var childNs, estimated float64
		if err := edgeRows.Scan(&srcNs, &srcName, &srcEnv, &dstNs, &dstName, &dstEnv, &e.CallCount, &e.AvgMs, &e.P95Ms, &e.MaxMs, &e.ErrorRate, &childNs, &estimated); err != nil {
			skips.Add(err)
			continue
		}
		source, target := apm.ServiceNodeID(srcNs, srcName, srcEnv), apm.ServiceNodeID(dstNs, dstName, dstEnv)
		if !nodeSet[source] || !nodeSet[target] {
			continue
		}
		e.Source = source
		e.Target = target
		e.RPS = sqlpart.RoundRPS(estimated / float64(sec))
		e.AvgMs = sqlpart.RoundTo(e.AvgMs, 2)
		e.P95Ms, e.MaxMs = sqlpart.RoundTo(e.P95Ms, 2), sqlpart.RoundTo(e.MaxMs, 2)
		e.ErrorRate = sqlpart.RoundTo(e.ErrorRate, 4)
		e.TimeSharePct = apm.TimeSharePct(childNs, ownNs[source])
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
	if byMinute {
		topo.CallMinutesAt = time.Now()
	}
	clientRows, err := r.client.Query(ctx, topologyClientQuery(timeConds, byMinute), timeArgs...)
	if err != nil {
		// 取不到时服务之间的图照样返回（只有被调方记的边、没有数据库节点），但要留痕；CallerSide 为 false
		skips.Add(fmt.Errorf("拓扑调用一侧的查询: %w", err))
	} else {
		defer clientRows.Close()
		var groups []apm.ClientCallGroup
		for clientRows.Next() {
			if len(groups) == maxCallerEdgeRows {
				topo.CallerEdgesTruncated = true
				break
			}
			var c apm.ClientCallGroup
			var minutes, minuteCalls, minuteErrors, minuteNs []uint64
			var addresses []string
			dest := []any{&c.Service, &c.Namespace, &c.Environment, &c.K8sNamespace, &c.DBSystem, &c.DBName, &c.PeerService, &c.PeerHost, &c.PeerPort,
				&c.Calls, &c.ErrorSpans, &c.Failures, &c.P95Ms, &c.P99Ms, &c.MaxMs, &c.DurationNs, &c.Estimated}
			if byMinute {
				dest = append(dest, &minutes, &minuteCalls, &minuteErrors, &minuteNs, &addresses)
			}
			if err := clientRows.Scan(dest...); err != nil {
				skips.Add(err)
				continue
			}
			if byMinute && len(topo.CallMinutes) < apm.MaxMinuteCalls && c.Outside() {
				if one, err := apm.CallMinutesFromSums(c.ClientCallKey, minutes, minuteCalls, minuteErrors, minuteNs); err != nil {
					skips.Add(err) // 合计照用，只少了每分钟的
				} else {
					one.Addresses = addresses
					topo.CallMinutes = append(topo.CallMinutes, one)
				}
			}
			groups = append(groups, c)
		}
		if err := clientRows.Err(); err != nil {
			skips.Add(fmt.Errorf("拓扑调用一侧的查询: %w", err))
		} else {
			topo.CallerSide, topo.CallerK8s = true, true
		}
		dbNodes, dbEdges, callerEdges := apm.FoldClientCalls(groups, nodeSet, ownNs, sec)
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
		       `+sqlpart.ServiceNamespaceExpr("")+` AS ns,
		       `+sqlpart.EnvExpr("")+` AS env,
		       `+sqlpart.EstimatedCount("")+` / %d AS rps,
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
		SELECT `+sqlpart.ServiceNamespaceExpr("t1")+` AS srcNs, t1.ServiceName AS srcName, `+sqlpart.EnvExpr("t1")+` AS srcEnv,
		       `+sqlpart.ServiceNamespaceExpr("t2")+` AS dstNs, t2.ServiceName AS dstName, `+sqlpart.EnvExpr("t2")+` AS dstEnv,
		       count() AS callCount,
		       avg(t2.Duration) / 1e6 AS avgMs,
		       quantile(0.95)(t2.Duration) / 1e6 AS p95Ms,
		       max(t2.Duration) / 1e6 AS maxMs,
		       countIf(t2.StatusCode = `+apm.SQLStatusCodeError+`) / count() AS errorRate,
		       sum(t2.Duration) AS childNs,
		       `+sqlpart.EstimatedCount("t2")+` AS estimated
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

// betweenServices 父段与子段（JOIN 里的两个别名）属于不同的服务。与节点同一个身份（apm.ServiceNodeID）：
// 只比名字的话，两个命名空间里同名的服务互相调用时，图上没有这条线
func betweenServices(parent, child string) string {
	differ := func(of func(alias string) string) string { return of(parent) + " != " + of(child) }
	name := func(alias string) string { return alias + ".ServiceName" }
	return "(" + differ(name) + " OR " + differ(sqlpart.ServiceNamespaceExpr) + " OR " + differ(sqlpart.EnvExpr) + ")"
}
