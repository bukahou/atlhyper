// trace_caller_edges.go 拓扑里只有调用一侧上报的那部分：数据库与没有对应服务端段的对端。

package query

import (
	"fmt"
	"strings"

	"AtlHyper/model_v3/apm"
)

// maxCallerEdgeRows 调用一侧的查询最多读多少行（按调用次数从多到少；dev / prod 共用 ClickHouse）
const maxCallerEdgeRows = 2000

// topologyClientQuery 调用一侧的段按（调用方的命名空间、服务名，数据库种类与库名，对端的 peer.service、主机、端口）一次扫描聚合。
// 数据库调用只按数据库分组（对端几列为空），别的调用只按对端分组（数据库两列为空），各组的分位数都是精确的。
// 失败数两种：errAll 是标了出错的（数据库的错误率照旧按它），failures 是不算调用方的问题的（与服务的错误率同一条规则）。
// 按调用次数从多到少，多取一行看是否到了上限
func topologyClientQuery(timeConds []string) string {
	db := spanAttrExpr(apm.AttrDBSystem)
	q := "quantiles(0.95, 0.99)(Duration)"
	return fmt.Sprintf(`
		SELECT ServiceName,
		       `+serviceNamespaceExpr("")+` AS ns,
		       `+envExpr("")+` AS env,
		       `+k8sNamespaceExpr("")+` AS k8sNs,
		       `+db+` AS dbSystem,
		       if(dbSystem != '', `+spanAttrExpr(apm.AttrDBNamespace)+`, '') AS dbName,
		       if(dbSystem = '', `+peerServiceExpr()+`, '') AS peerService,
		       if(dbSystem = '', `+peerHostExpr()+`, '') AS peerHost,
		       if(dbSystem = '', `+peerPortExpr()+`, '') AS peerPort,
		       count() AS calls,
		       countIf(StatusCode = `+apm.SQLStatusCodeError+`) AS errAll,
		       countIf(`+serverFailureCond()+`) AS failures,
		       arrayElement(`+q+`, 1) / 1e6 AS p95Ms,
		       arrayElement(`+q+`, 2) / 1e6 AS p99Ms,
		       toFloat64(sum(Duration)) AS durNs
		FROM otel_traces
		WHERE SpanKind = `+apm.SQLSpanKindClient+` AND %s
		GROUP BY ServiceName, ns, env, k8sNs, dbSystem, dbName, peerService, peerHost, peerPort
		ORDER BY calls DESC
		LIMIT %d
	`, strings.Join(timeConds, " AND "), maxCallerEdgeRows+1)
}

// clientRow topologyClientQuery 的一行
type clientRow struct {
	service, ns, env, k8sNs, dbSystem, dbName, peerService, peerHost, peerPort string
	calls, errAll, failures                                                    uint64
	p95Ms, p99Ms, durNs                                                        float64
}

// foldClientRows 调用一侧的各组 → 数据库节点（一个库一个，取调用最多的那组的数）、服务 → 数据库的边（调用方是拓扑里的服务时）、调用一侧的边。
// ownNs 是各服务服务端段的时长之和（时间占比的分母），sec 是时间窗的秒数
func foldClientRows(rows []clientRow, nodeSet map[string]bool, ownNs map[string]float64, sec int64) (dbNodes []apm.TopologyNode, dbEdges []apm.TopologyEdge, callerEdges []apm.CallerEdge) {
	callerEdges = []apm.CallerEdge{}
	dbNodeSet := map[string]bool{}
	for _, c := range rows {
		if c.calls == 0 {
			continue
		}
		calls := int64(c.calls)
		rps := roundRPS(float64(calls) / float64(sec))
		svcID := apm.ServiceNodeID(c.ns, c.service, c.env)
		if c.dbSystem == "" {
			callerEdges = append(callerEdges, apm.CallerEdge{
				Namespace: c.ns, Service: c.service, Environment: c.env, K8sNamespace: c.k8sNs,
				PeerService: c.peerService, PeerHost: c.peerHost, PeerPort: c.peerPort,
				Calls: calls, Errors: int64(c.failures), RPS: rps, P95Ms: roundTo(c.p95Ms, 2), DurationNs: c.durNs,
				TimeSharePct: timeSharePct(c.durNs, ownNs[svcID]),
			})
			continue
		}
		errorRate := float64(c.errAll) / float64(calls)
		dbID := c.dbSystem + ":" + c.dbName
		if !dbNodeSet[dbID] {
			dbNodeSet[dbID] = true
			successRate := 1 - errorRate
			dbNodes = append(dbNodes, apm.TopologyNode{
				Id: dbID, Name: apm.DatabaseNodeName(c.dbSystem, c.dbName), Type: "database", RPS: rps,
				SuccessRate: roundTo(successRate, 4), P95Ms: roundTo(c.p95Ms, 2), P99Ms: roundTo(c.p99Ms, 2), Status: nodeStatus(successRate),
			})
		}
		if nodeSet[svcID] {
			dbEdges = append(dbEdges, apm.TopologyEdge{
				Source: svcID, Target: dbID, CallCount: calls, RPS: rps,
				AvgMs: roundTo(c.durNs/float64(calls)/1e6, 2), P95Ms: roundTo(c.p95Ms, 2), ErrorRate: roundTo(errorRate, 4),
				TimeSharePct: timeSharePct(c.durNs, ownNs[svcID]),
			})
		}
	}
	return dbNodes, dbEdges, callerEdges
}
