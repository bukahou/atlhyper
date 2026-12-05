package query

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

// maxEdgeSeriesRows 调用关系曲线一共最多读多少行（调用关系 × 格；dev / prod 共用 ClickHouse）
const maxEdgeSeriesRows = 20000

// edgeSeriesServiceQuery 服务之间的调用按格统计：与拓扑的边同一个认法（父段与子段属于不同服务），格按子段的时刻分；
// 调用方的命名空间给了才筛（参数顺序：t1 的起止、t2 的起止、命名空间两次）
func edgeSeriesServiceQuery(step int64, t1Conds, t2Conds []string) string {
	return fmt.Sprintf(`
		SELECT concat(`+serviceNamespaceExpr("t1")+`, '/', t1.ServiceName) AS source,
		       concat(`+serviceNamespaceExpr("t2")+`, '/', t2.ServiceName) AS target,
		       toStartOfInterval(t2.Timestamp, INTERVAL %d SECOND) AS bucket,
		       count() AS calls,
		       quantile(0.95)(t2.Duration) / 1e6 AS p95Ms
		FROM otel_traces t1
		JOIN otel_traces t2 ON t1.SpanId = t2.ParentSpanId AND t1.TraceId = t2.TraceId
		WHERE t1.ServiceName != t2.ServiceName AND %s AND %s
		  AND (? = '' OR `+serviceNamespaceExpr("t1")+` = ?)
		GROUP BY source, target, bucket
		ORDER BY source, target, bucket
		LIMIT %d
	`, step, strings.Join(t1Conds, " AND "), strings.Join(t2Conds, " AND "), maxEdgeSeriesRows)
}

// edgeSeriesDBQuery 服务调数据库按格统计（与拓扑的数据库节点同一个认法：调用一侧的段带数据库种类）
func edgeSeriesDBQuery(step int64, conds []string) string {
	return fmt.Sprintf(`
		SELECT concat(`+serviceNamespaceExpr("")+`, '/', ServiceName) AS source,
		       concat(`+spanAttrExpr(apm.AttrDBSystem)+`, ':', `+spanAttrExpr(apm.AttrDBNamespace)+`) AS target,
		       toStartOfInterval(Timestamp, INTERVAL %d SECOND) AS bucket,
		       count() AS calls,
		       quantile(0.95)(Duration) / 1e6 AS p95Ms
		FROM otel_traces
		WHERE SpanKind = `+apm.SQLSpanKindClient+` AND `+spanAttrExpr(apm.AttrDBSystem)+` != '' AND %s
		  AND (? = '' OR `+serviceNamespaceExpr("")+` = ?)
		GROUP BY source, target, bucket
		ORDER BY source, target, bucket
		LIMIT %d
	`, step, strings.Join(conds, " AND "), maxEdgeSeriesRows)
}

// GetEdgeSeries 调用关系按格的调用次数与 P95（服务之间、服务调数据库各一条查询）
func (r *traceRepository) GetEdgeSeries(ctx context.Context, namespace, startTime, endTime string, stepSeconds int64) (*apm.EdgeSeries, error) {
	if stepSeconds < command.MinHistoryStepSeconds {
		return nil, fmt.Errorf("edge series: 格宽须至少 %d 秒", command.MinHistoryStepSeconds)
	}
	skips := newScanSkips("GetEdgeSeries")
	defer skips.report()
	out := &apm.EdgeSeries{StepSeconds: stepSeconds, Edges: []apm.EdgeTimeSeries{}}
	byKey := map[[2]string]*apm.EdgeTimeSeries{}
	read := func(query, kind string, args []any) error {
		rows, err := r.client.Query(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		n := 0
		for rows.Next() {
			var source, target string
			var at time.Time
			var calls uint64
			var p95 float64
			if err := rows.Scan(&source, &target, &at, &calls, &p95); err != nil {
				skips.add(err)
				continue
			}
			n++
			k := [2]string{source, target}
			e := byKey[k]
			if e == nil {
				e = &apm.EdgeTimeSeries{Source: source, Target: target, Kind: kind}
				byKey[k] = e
			}
			e.Calls += int64(calls)
			e.Points = append(e.Points, apm.EdgePoint{At: at.UTC(), Calls: int64(calls), P95Ms: roundTo(p95, 2)})
		}
		if n >= maxEdgeSeriesRows {
			out.Truncated = true
		}
		return rows.Err()
	}
	t1Conds, timeArgs := traceTimeCondition("t1.Timestamp", 0, startTime, endTime)
	t2Conds, _ := traceTimeCondition("t2.Timestamp", 0, startTime, endTime)
	args := append(append(append([]any{}, timeArgs...), timeArgs...), namespace, namespace)
	if err := read(edgeSeriesServiceQuery(stepSeconds, t1Conds, t2Conds), "service", args); err != nil {
		return nil, fmt.Errorf("edge series: %w", err)
	}
	conds, timeArgs := traceTimeCondition("Timestamp", 0, startTime, endTime)
	if err := read(edgeSeriesDBQuery(stepSeconds, conds), "database", append(timeArgs, namespace, namespace)); err != nil {
		// 数据库那一部分取不到时服务之间的照样返回，但要留痕
		skips.add(fmt.Errorf("edge series 数据库: %w", err))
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
