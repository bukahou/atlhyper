package trace

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/model/apm"
	"AtlHyper/model/command"
)

// maxEdgeSeriesRows 调用关系曲线一共最多读多少行（调用关系 × 格；dev / prod 共用 ClickHouse）
const maxEdgeSeriesRows = 20000

// edgeSeriesServiceQuery 服务之间的调用按格统计：与拓扑的边同一个认法（父段与子段属于不同服务），格按子段的时刻分；
// 两端按（命名空间，服务名，环境），Id 由 apm.ServiceNodeID 在 Go 里拼（与拓扑同一拼法）；
// 调用方的命名空间给了才筛（参数顺序：t1 的起止、t2 的起止、命名空间两次）
func edgeSeriesServiceQuery(step int64, t1Conds, t2Conds []string) string {
	return fmt.Sprintf(`
		SELECT `+sqlpart.ServiceNamespaceExpr("t1")+` AS srcNs, t1.ServiceName AS srcName, `+sqlpart.EnvExpr("t1")+` AS srcEnv,
		       `+sqlpart.ServiceNamespaceExpr("t2")+` AS dstNs, t2.ServiceName AS dstName, `+sqlpart.EnvExpr("t2")+` AS dstEnv,
		       toStartOfInterval(t2.Timestamp, INTERVAL %d SECOND) AS bucket,
		       count() AS calls,
		       quantile(0.95)(t2.Duration) / 1e6 AS p95Ms
		FROM otel_traces t1
		JOIN otel_traces t2 ON t1.SpanId = t2.ParentSpanId AND t1.TraceId = t2.TraceId
		WHERE `+betweenServices("t1", "t2")+` AND %s AND %s
		  AND (? = '' OR `+sqlpart.ServiceNamespaceExpr("t1")+` = ?)
		GROUP BY srcNs, srcName, srcEnv, dstNs, dstName, dstEnv, bucket
		ORDER BY srcNs, srcName, srcEnv, dstNs, dstName, dstEnv, bucket
		LIMIT %d
	`, step, strings.Join(t1Conds, " AND "), strings.Join(t2Conds, " AND "), maxEdgeSeriesRows)
}

// edgeSeriesClientQuery 调用一侧的段按格统计（一次扫描）：数据库调用按（调用方、数据库种类与库名）分组，
// 与拓扑的数据库节点同一个认法；其余按（调用方、对端的 peer.service、主机、端口）分组，与拓扑的 CallerEdges 同一个认法。
// 调用方的命名空间给了才筛（参数顺序：起止、命名空间两次）
func edgeSeriesClientQuery(step int64, conds []string) string {
	return fmt.Sprintf(`
		SELECT ServiceName,
		       `+sqlpart.ServiceNamespaceExpr("")+` AS ns,
		       `+sqlpart.EnvExpr("")+` AS env,
		       `+sqlpart.K8sNamespaceExpr("")+` AS k8sNs,
		       `+sqlpart.SpanAttrExpr(apm.AttrDBSystem)+` AS dbSystem,
		       if(dbSystem != '', `+sqlpart.SpanAttrExpr(apm.AttrDBNamespace)+`, '') AS dbName,
		       if(dbSystem = '', `+peerServiceExpr()+`, '') AS peerService,
		       if(dbSystem = '', `+PeerHostExpr()+`, '') AS peerHost,
		       if(dbSystem = '', `+PeerPortExpr()+`, '') AS peerPort,
		       toStartOfInterval(Timestamp, INTERVAL %d SECOND) AS bucket,
		       count() AS calls,
		       countIf(`+ServerFailureCond()+`) AS errors,
		       quantile(0.95)(Duration) / 1e6 AS p95Ms
		FROM otel_traces
		WHERE SpanKind = `+apm.SQLSpanKindClient+` AND %s
		  AND (? = '' OR `+sqlpart.ServiceNamespaceExpr("")+` = ?)
		GROUP BY ServiceName, ns, env, k8sNs, dbSystem, dbName, peerService, peerHost, peerPort, bucket
		ORDER BY ServiceName, ns, env, k8sNs, dbSystem, dbName, peerService, peerHost, peerPort, bucket
		LIMIT %d
	`, step, strings.Join(conds, " AND "), maxEdgeSeriesRows)
}

// GetEdgeSeries 调用关系按格的调用次数与 P95：服务之间（被调方的视角，JOIN）一条查询，调用一侧（数据库与对端）一条查询
func (r *traceRepository) GetEdgeSeries(ctx context.Context, namespace, startTime, endTime string, stepSeconds int64) (*apm.EdgeSeries, error) {
	if stepSeconds < command.MinHistoryStepSeconds {
		return nil, fmt.Errorf("edge series: 格宽须至少 %d 秒", command.MinHistoryStepSeconds)
	}
	skips := sqlpart.NewScanSkips("GetEdgeSeries")
	defer skips.Report()
	out := &apm.EdgeSeries{StepSeconds: stepSeconds, Edges: []apm.EdgeTimeSeries{}}
	byKey := map[[2]string]*apm.EdgeTimeSeries{}
	add := func(source, target, kind string, p apm.EdgePoint) {
		k := [2]string{source, target}
		e := byKey[k]
		if e == nil {
			e = &apm.EdgeTimeSeries{Source: source, Target: target, Kind: kind}
			byKey[k] = e
		}
		e.Calls += p.Calls
		e.Points = append(e.Points, p)
	}

	t1Conds, timeArgs := TraceTimeCondition("t1.Timestamp", 0, startTime, endTime)
	t2Conds, _ := TraceTimeCondition("t2.Timestamp", 0, startTime, endTime)
	args := append(append(append([]any{}, timeArgs...), timeArgs...), namespace, namespace)
	rows, err := r.client.Query(ctx, edgeSeriesServiceQuery(stepSeconds, t1Conds, t2Conds), args...)
	if err != nil {
		return nil, fmt.Errorf("edge series: %w", err)
	}
	n := 0
	for rows.Next() {
		var srcNs, srcName, srcEnv, dstNs, dstName, dstEnv string
		var at time.Time
		var calls uint64
		var p95 float64
		if err := rows.Scan(&srcNs, &srcName, &srcEnv, &dstNs, &dstName, &dstEnv, &at, &calls, &p95); err != nil {
			skips.Add(err)
			continue
		}
		n++
		source, target := apm.ServiceNodeID(srcNs, srcName, srcEnv), apm.ServiceNodeID(dstNs, dstName, dstEnv)
		add(source, target, "service", apm.EdgePoint{At: at.UTC(), Calls: int64(calls), P95Ms: sqlpart.RoundTo(p95, 2)})
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, fmt.Errorf("edge series: %w", err)
	}
	if n >= maxEdgeSeriesRows {
		out.Truncated = true
	}

	conds, timeArgs := TraceTimeCondition("Timestamp", 0, startTime, endTime)
	if callers, truncated, err := r.readClientSeries(ctx, edgeSeriesClientQuery(stepSeconds, conds), append(timeArgs, namespace, namespace), add, skips); err != nil {
		// 调用一侧那一部分取不到时服务之间的照样返回（没有数据库与调用方的视角），但要留痕；CallerSide 为 false
		skips.Add(fmt.Errorf("edge series 调用一侧: %w", err))
	} else {
		out.Callers, out.CallerSide, out.CallerK8s = callers, true, true
		out.Truncated = out.Truncated || truncated
	}

	for _, e := range byKey {
		out.Edges = append(out.Edges, *e)
	}
	sort.Slice(out.Edges, func(i, j int) bool {
		if out.Edges[i].Source != out.Edges[j].Source {
			return out.Edges[i].Source < out.Edges[j].Source
		}
		return out.Edges[i].Target < out.Edges[j].Target
	})
	return out, nil
}

// readClientSeries 读 edgeSeriesClientQuery：数据库调用经 addDB 并进 Edges（种类 database），其余按（调用方、对端）成 CallerEdgeSeries
func (r *traceRepository) readClientSeries(ctx context.Context, query string, args []any, addDB func(source, target, kind string, p apm.EdgePoint), skips *sqlpart.ScanSkips) ([]apm.CallerEdgeSeries, bool, error) {
	rows, err := r.client.Query(ctx, query, args...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	callers := []apm.CallerEdgeSeries{}
	n := 0
	for rows.Next() {
		var svc, ns, env, k8sNs, dbSystem, dbName, peerSvc, host, port string
		var at time.Time
		var calls, errs uint64
		var p95 float64
		if err := rows.Scan(&svc, &ns, &env, &k8sNs, &dbSystem, &dbName, &peerSvc, &host, &port, &at, &calls, &errs, &p95); err != nil {
			skips.Add(err)
			continue
		}
		n++
		p := apm.EdgePoint{At: at.UTC(), Calls: int64(calls), P95Ms: sqlpart.RoundTo(p95, 2)}
		if dbSystem != "" {
			addDB(apm.ServiceNodeID(ns, svc, env), dbSystem+":"+dbName, "database", p)
			continue
		}
		p.Errors = int64(errs)
		k := len(callers) - 1
		if k < 0 || callers[k].Namespace != ns || callers[k].Service != svc || callers[k].Environment != env || callers[k].K8sNamespace != k8sNs ||
			callers[k].PeerService != peerSvc || callers[k].PeerHost != host || callers[k].PeerPort != port {
			callers = append(callers, apm.CallerEdgeSeries{Namespace: ns, Service: svc, Environment: env, K8sNamespace: k8sNs,
				PeerService: peerSvc, PeerHost: host, PeerPort: port})
			k++
		}
		callers[k].Calls += p.Calls
		callers[k].Points = append(callers[k].Points, p)
	}
	return callers, n >= maxEdgeSeriesRows, rows.Err()
}
