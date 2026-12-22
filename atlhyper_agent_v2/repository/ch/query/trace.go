// Package query ClickHouse 按需查询仓库实现
package query

import (
	"context"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/common/logger"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

// traceRepository Trace 查询仓库
type traceRepository struct {
	client sdk.ClickHouseClient
}

// NewTraceQueryRepository 创建 Trace 查询仓库
func NewTraceQueryRepository(client sdk.ClickHouseClient) repository.TraceQueryRepository {
	return &traceRepository{client: client}
}

// traceTimeCondition 构建时间条件和参数
// 绝对时间（startTime/endTime）优先于相对时间（since）
func traceTimeCondition(col string, since time.Duration, startTime, endTime string) ([]string, []any) {
	if startTime != "" && endTime != "" {
		if startT, err := time.Parse(time.RFC3339Nano, startTime); err == nil {
			if endT, err := time.Parse(time.RFC3339Nano, endTime); err == nil {
				return []string{col + " >= ?", col + " <= ?"}, []any{startT, endT}
			}
		}
	}
	sec := sinceSeconds(since)
	return []string{fmt.Sprintf("%s >= now() - INTERVAL %d SECOND", col, sec)}, nil
}

// traceTimeSec 返回绝对时间范围的秒数，或 since 秒数（用于 RPS 分母等）
func traceTimeSec(since time.Duration, startTime, endTime string) int64 {
	if startTime != "" && endTime != "" {
		if startT, err := time.Parse(time.RFC3339Nano, startTime); err == nil {
			if endT, err := time.Parse(time.RFC3339Nano, endTime); err == nil {
				sec := int64(endT.Sub(startT).Seconds())
				if sec > 0 {
					return sec
				}
			}
		}
	}
	return sinceSeconds(since)
}

// rootCandidateCols 认根要的列：这条链路全部段的 SpanId，与可能是根的段（入口段或没有父段的段）的
// 开始时刻、SpanId、父段、服务、操作名。根由 Go 按 apm.PickRoot 认（与链路详情的瀑布图同一个判法），
// ⛔ 不在 SQL 里按「最早的入口段」认：各节点时钟差几毫秒时会认成下游的入口段。
// 只收入口段与没有父段的段做候选，聚合时不必带上每一段的全部字段。
func rootCandidateCols() string {
	cands := "groupArrayIf((toUnixTimestamp64Nano(Timestamp), SpanId, ParentSpanId, ServiceName, " + operationExpr() + "), " +
		"SpanKind = " + apm.SQLSpanKindServer + " OR ParentSpanId = '') AS cands"
	return "groupArray(SpanId) AS ids,\n" +
		"\t\t       arrayMap(x -> x.1, " + cands + ") AS candTs,\n" +
		"\t\t       arrayMap(x -> x.2, cands) AS candId,\n" +
		"\t\t       arrayMap(x -> x.3, cands) AS candParent,\n" +
		"\t\t       arrayMap(x -> x.4, cands) AS candSvc,\n" +
		"\t\t       arrayMap(x -> x.5, cands) AS candOp"
}

// rootColumns rootCandidateCols 的扫描目标
type rootColumns struct {
	ids, candID, candParent, candSvc, candOp []string
	candTs                                   []int64
}

func (c *rootColumns) dest() []any {
	return []any{&c.ids, &c.candTs, &c.candID, &c.candParent, &c.candSvc, &c.candOp}
}

// root 认出的根请求（服务、操作名）；没有候选时为空串
func (c *rootColumns) root() (service, operation string) {
	n := min(len(c.candTs), len(c.candID), len(c.candParent), len(c.candSvc), len(c.candOp))
	cands := make([]apm.RootCandidate, n)
	for i := range n {
		cands[i] = apm.RootCandidate{SpanID: c.candID[i], ParentSpanID: c.candParent[i], Service: c.candSvc[i], Operation: c.candOp[i], Timestamp: time.Unix(0, c.candTs[i])}
	}
	r, _ := apm.PickRoot(c.ids, cands)
	return r.Service, r.Operation
}

// buildListTracesQuery 构造 trace 列表聚合查询。
//
// ⚠️ 两段式结构是硬约束（有测试守护）：过滤条件（service / operation /
// status_code …）只用于内层子查询**定位 TraceId 集合**，外层对完整 trace
// 聚合。条件若直接写进聚合层，spanCount / serviceCount / rootService
// 都会基于残缺 span 集合计算（实测失真：1 span/1 服务 vs 真实 3/2）。
//
// 外层不带时间窗：otel_traces 走 7 天 TTL（当前万级行数），全表按
// TraceId IN 过滤的代价可忽略；若未来量级上升，再给外层加放宽的时间窗
// （必须比内层宽出单条 trace 的最大时长，否则边缘 span 会被截掉）。
func buildListTracesQuery(where, orderBy string, limit int) string {
	return fmt.Sprintf(`
		SELECT TraceId,
		       min(Timestamp) AS ts,
		       %s,
		       max(Duration) / 1e6 AS durationMs,
		       count() AS spanCount,
		       count(DISTINCT ServiceName) AS serviceCount,
		       groupArray(DISTINCT ServiceName) AS services,
		       countIf(StatusCode = `+apm.SQLStatusCodeError+`) > 0 AS hasError,
		       anyIf(
		           Events.Attributes[indexOf(Events.Name, 'exception')]['exception.type'],
		           indexOf(Events.Name, 'exception') > 0
		       ) AS errorType,
		       anyIf(
		           Events.Attributes[indexOf(Events.Name, 'exception')]['exception.message'],
		           indexOf(Events.Name, 'exception') > 0
		       ) AS errorMessage
		FROM otel_traces
		WHERE TraceId IN (
		    SELECT DISTINCT TraceId FROM otel_traces WHERE %s
		)
		GROUP BY TraceId
		ORDER BY %s
		LIMIT %d
	`, rootCandidateCols(), where, orderBy, limit)
}

// traceStatusCondition 状态码条件：statusCode 是具体的码（如 503）时按原值比；
// 是一类（如 5xx，见 command.TraceStatusClasses）时比首位、且是三位数
func traceStatusCondition(statusCode string) (string, []any) {
	attr := httpStatusExpr()
	if command.TraceStatusClasses[statusCode] {
		return "startsWith(" + attr + ", ?) AND length(" + attr + ") = 3", []any{statusCode[:1]}
	}
	return attr + " = ?", []any{statusCode}
}

// ListTraces 查询 Trace 列表（按 TraceId 聚合）。statusCode 可以是具体的码，也可以是一类（如 5xx）
func (r *traceRepository) ListTraces(ctx context.Context, service string, scope apm.ServiceScope, operation string, minDurationMs float64, limit int, since time.Duration, sortBy string, startTime, endTime string, statusCode, method string) ([]apm.TraceSummary, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 2000 {
		limit = 2000
	}

	// 构建 WHERE
	timeConds, timeArgs := traceTimeCondition("Timestamp", since, startTime, endTime)
	conditions := timeConds
	args := timeArgs

	if service != "" {
		svcConds, svcArgs := serviceEnvCond(service, scope.Namespace, scope.Env)
		conditions = append(conditions, svcConds...)
		args = append(args, svcArgs...)
	}
	if operation != "" {
		conditions = append(conditions, operationExpr()+" = ?") // 操作名与接口统计同一条规则
		args = append(args, operation)
	}
	if minDurationMs > 0 {
		conditions = append(conditions, "Duration >= ?")
		args = append(args, int64(minDurationMs*1e6)) // ms → ns
	}
	if statusCode != "" {
		cond, condArgs := traceStatusCondition(statusCode)
		conditions = append(conditions, cond)
		args = append(args, condArgs...)
	}
	if method != "" {
		conditions = append(conditions, spanAttrExpr(apm.AttrHTTPMethod)+" = ?")
		args = append(args, method)
	}

	where := strings.Join(conditions, " AND ")

	orderBy := "ts DESC"
	if sortBy == "duration_desc" {
		orderBy = "durationMs DESC"
	}

	query := buildListTracesQuery(where, orderBy, limit)

	rows, err := r.client.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list traces: %w", err)
	}
	defer rows.Close()

	var result []apm.TraceSummary
	for rows.Next() {
		var t apm.TraceSummary
		var hasErr uint8
		var rc rootColumns
		dest := append([]any{&t.TraceId, &t.Timestamp}, rc.dest()...)
		dest = append(dest, &t.DurationMs, &t.SpanCount, &t.ServiceCount, &t.Services, &hasErr, &t.ErrorType, &t.ErrorMessage)
		if err := rows.Scan(dest...); err != nil {
			continue
		}
		t.RootService, t.RootOperation = rc.root()
		t.HasError = hasErr > 0
		t.DurationMs = roundTo(t.DurationMs, 2)
		result = append(result, t)
	}
	if result == nil {
		result = []apm.TraceSummary{}
	}
	return result, rows.Err()
}

// GetTraceDetail 查询 Trace 详情（所有 Span）
func (r *traceRepository) GetTraceDetail(ctx context.Context, traceID string) (*apm.TraceDetail, error) {
	if traceID == "" {
		return nil, fmt.Errorf("traceID is required")
	}

	query := `
		SELECT Timestamp, TraceId, SpanId, ParentSpanId, SpanName, SpanKind,
		       ServiceName, Duration, StatusCode, StatusMessage,
		       SpanAttributes, ResourceAttributes, Events.Timestamp, Events.Name, Events.Attributes
		FROM otel_traces
		WHERE TraceId = ? AND Timestamp >= ? AND Timestamp <= ?
		ORDER BY Timestamp
	`

	from, to, err := traceWindow(ctx, r.client, traceID, time.Now())
	if err != nil {
		return nil, err
	}
	rows, err := r.client.Query(ctx, query, traceID, from, to)
	if err != nil {
		return nil, fmt.Errorf("get trace detail: %w", err)
	}
	defer rows.Close()

	var spans []apm.Span
	serviceSet := make(map[string]bool)

	for rows.Next() {
		var s apm.Span
		var spanAttrs map[string]string
		var resAttrs map[string]string
		var eventTimestamps []time.Time
		var eventNames []string
		var eventAttrs []map[string]string

		if err := rows.Scan(
			&s.Timestamp, &s.TraceId, &s.SpanId, &s.ParentSpanId,
			&s.SpanName, &s.SpanKind, &s.ServiceName, &s.Duration,
			&s.StatusCode, &s.StatusMessage,
			&spanAttrs, &resAttrs,
			&eventTimestamps, &eventNames, &eventAttrs,
		); err != nil {
			continue
		}

		s.DurationMs = parseDurationNanos(s.Duration)
		serviceSet[s.ServiceName] = true

		// 属性的新旧名字都认（apm/semconv.go）
		s.Operation = apm.OperationOf(s.SpanKind, s.SpanName, spanAttrs)
		s.HTTP = apm.HTTPOf(s.SpanKind, spanAttrs)
		s.DB = apm.DBOf(spanAttrs)
		s.RPC = apm.RPCOf(spanAttrs)
		s.Peer = apm.SpanPeerOf(s.SpanKind, spanAttrs)

		// 解析 Resource 属性
		s.Resource = apm.SpanResource{
			ServiceVersion: apm.ResAttrServiceVersion.From(resAttrs),
			InstanceId:     apm.ResAttrServiceInstance.From(resAttrs),
			PodName:        apm.ResAttrK8sPod.From(resAttrs),
			NodeName:       apm.ResAttrK8sNode.From(resAttrs),
			DeploymentName: apm.ResAttrK8sDeployment.From(resAttrs),
			NamespaceName:  apm.ResAttrK8sNamespace.From(resAttrs),
			ClusterName:    apm.ResAttrK8sCluster.From(resAttrs),
		}

		// 解析 Events
		for i := 0; i < len(eventNames) && i < len(eventTimestamps); i++ {
			evt := apm.SpanEvent{
				Timestamp: eventTimestamps[i],
				Name:      eventNames[i],
			}
			if i < len(eventAttrs) {
				evt.Attributes = eventAttrs[i]
			}
			s.Events = append(s.Events, evt)
		}

		// 从 Events 提取结构化错误信息
		for _, evt := range s.Events {
			if evt.Name == apm.EventNameException {
				s.Error = &apm.SpanError{
					Type:       evt.Attributes[apm.AttrExceptionType],
					Message:    evt.Attributes[apm.AttrExceptionMessage],
					Stacktrace: evt.Attributes[apm.AttrExceptionStacktrace],
				}
				break
			}
		}

		spans = append(spans, s)
	}

	if len(spans) == 0 {
		return nil, fmt.Errorf("trace not found: %s", traceID)
	}

	apm.AttachPeerServices(spans)

	// 错误证据链：用同 trace 带异常的日志（WARN 及以上）为没有异常事件的 Error span
	// 回填证据（见 trace_errors.go）。查询失败只损失增强信息，不影响详情。
	attachLogErrors(spans, r.queryTraceErrorLogs(ctx, traceID, from, to))

	// 计算整体 duration
	var maxDuration float64
	for _, s := range spans {
		if s.DurationMs > maxDuration {
			maxDuration = s.DurationMs
		}
	}

	detail := &apm.TraceDetail{
		TraceId:      traceID,
		DurationMs:   roundTo(maxDuration, 2),
		ServiceCount: len(serviceSet),
		SpanCount:    len(spans),
		Spans:        apm.LayoutSpans(spans),
	}
	detail.DropGenAIEventContent() // 提示词与回答不经链路详情传出
	return detail, rows.Err()
}

// maxListServices 服务列表一次最多几行（命名空间 × 服务 × 环境），远多于正常集群
const maxListServices = 2000

// listServicesQuery 服务端的段按（服务名，命名空间，环境）聚合；带出 K8s 落点（K8s 命名空间、工作负载、任一个 Pod）
func listServicesQuery(sec int64, whereClause string) string {
	return fmt.Sprintf(`
		SELECT ServiceName,
		       `+serviceNamespaceExpr("")+` AS ns,
		       `+envExpr("")+` AS env,
		       anyLast(`+resourceAttrExpr("", apm.ResAttrK8sDeployment)+`) AS workload,
		       anyLast(`+k8sNamespaceExpr("")+`) AS k8sNs,
		       anyLast(`+workloadRefExpr()+`) AS workloadRef,
		       anyLast(`+resourceAttrExpr("", apm.ResAttrK8sPod)+`) AS pod,
		       count() AS spanCount,
		       countIf(`+serverFailureCond()+`) AS errorCount,
		       1 - countIf(`+serverFailureCond()+`) / count() AS successRate,
		       avg(Duration) / 1e6 AS avgMs,
		       arrayElement(quantiles(0.50, 0.95, 0.99)(Duration), 1) / 1e6 AS p50Ms,
		       arrayElement(quantiles(0.50, 0.95, 0.99)(Duration), 2) / 1e6 AS p95Ms,
		       arrayElement(quantiles(0.50, 0.95, 0.99)(Duration), 3) / 1e6 AS p99Ms,
		       count() / %d AS rps,
		       max(Timestamp) AS latestSpan,
		       maxIf(Timestamp, Duration > %d) AS latestSlow
		FROM otel_traces
		WHERE %s
		GROUP BY ServiceName, ns, env
		LIMIT %d
	`, sec, int64(apm.HighP99LatencyMs*time.Millisecond), whereClause, maxListServices)
}

// ListServices 查询服务列表（聚合统计）：一行 =（服务名，命名空间，环境）
func (r *traceRepository) ListServices(ctx context.Context, since time.Duration, startTime, endTime string) ([]apm.APMService, error) {
	sec := traceTimeSec(since, startTime, endTime)
	timeConds, timeArgs := traceTimeCondition("Timestamp", since, startTime, endTime)

	whereClause := "SpanKind = " + apm.SQLSpanKindServer
	for _, c := range timeConds {
		whereClause += " AND " + c
	}
	query := listServicesQuery(sec, whereClause)

	rows, err := r.client.Query(ctx, query, timeArgs...)
	if err != nil {
		return nil, fmt.Errorf("list services: %w", err)
	}
	defer rows.Close()

	skips := newScanSkips("listServices")
	defer skips.report()
	var result []apm.APMService
	for rows.Next() {
		var s apm.APMService
		var latestSpan, latestSlow time.Time
		var workloadRef string
		if err := rows.Scan(
			&s.Name, &s.Namespace, &s.Environment, &s.Workload, &s.K8sNamespace, &workloadRef, &s.Pod, &s.SpanCount, &s.ErrorCount,
			&s.SuccessRate, &s.AvgDurationMs, &s.P50Ms, &s.P95Ms, &s.P99Ms, &s.RPS, &latestSpan, &latestSlow,
		); err != nil {
			skips.add(err)
			continue
		}
		s.WorkloadKind, s.WorkloadName = apm.SplitWorkloadRef(workloadRef)
		s.LatestSpanUnixNano = latestSpan.UnixNano()
		if latestSlow.Unix() > 0 { // 一个慢请求都没有时 maxIf 给的是 1970-01-01
			s.LatestSlowUnixNano = latestSlow.UnixNano()
		}
		s.SuccessRate = roundTo(s.SuccessRate, 4)
		s.AvgDurationMs = roundTo(s.AvgDurationMs, 2)
		s.P50Ms = roundTo(s.P50Ms, 2)
		s.P95Ms = roundTo(s.P95Ms, 2)
		s.P99Ms = roundTo(s.P99Ms, 2)
		s.RPS = roundRPS(s.RPS)
		result = append(result, s)
	}
	if result == nil {
		result = []apm.APMService{}
	}
	return result, rows.Err()
}

// maxListOperations 接口统计一次最多几行（按请求数从多到少）
const maxListOperations = 5000

// listOperationsQuery 服务端的段按（服务名，命名空间，环境，操作名）聚合：两个命名空间（或两个环境）里同名的服务各算各的
func listOperationsQuery(sec int64, whereClause string) string {
	return fmt.Sprintf(`
		SELECT ServiceName,
		       `+serviceNamespaceExpr("")+` AS ns,
		       `+envExpr("")+` AS env,
		       `+operationExpr()+` AS operation,
		       count() AS spanCount,
		       countIf(`+serverFailureCond()+`) AS errorCount,
		       1 - countIf(`+serverFailureCond()+`) / count() AS successRate,
		       avg(Duration) / 1e6 AS avgMs,
		       quantiles(0.50, 0.95, 0.99)(Duration) AS qs,
		       qs[1] / 1e6 AS p50Ms,
		       qs[2] / 1e6 AS p95Ms,
		       qs[3] / 1e6 AS p99Ms,
		       count() / %d AS rps
		FROM otel_traces
		WHERE %s
		GROUP BY ServiceName, ns, env, operation
		ORDER BY spanCount DESC
		LIMIT %d
	`, sec, whereClause, maxListOperations)
}

// ListOperations 查询操作级聚合统计（按服务名、命名空间、环境、操作名）
func (r *traceRepository) ListOperations(ctx context.Context, since time.Duration, startTime, endTime string) ([]apm.OperationStats, error) {
	sec := traceTimeSec(since, startTime, endTime)
	timeConds, timeArgs := traceTimeCondition("Timestamp", since, startTime, endTime)

	whereClause := "SpanKind = " + apm.SQLSpanKindServer
	for _, c := range timeConds {
		whereClause += " AND " + c
	}
	query := listOperationsQuery(sec, whereClause)

	rows, err := r.client.Query(ctx, query, timeArgs...)
	if err != nil {
		return nil, fmt.Errorf("list operations: %w", err)
	}
	defer rows.Close()

	skips := newScanSkips("listOperations")
	defer skips.report()
	var result []apm.OperationStats
	for rows.Next() {
		var o apm.OperationStats
		var qs []float64
		if err := rows.Scan(
			&o.ServiceName, &o.Namespace, &o.Environment, &o.OperationName, &o.SpanCount, &o.ErrorCount,
			&o.SuccessRate, &o.AvgDurationMs, &qs, &o.P50Ms, &o.P95Ms, &o.P99Ms, &o.RPS,
		); err != nil {
			skips.add(err)
			continue
		}
		o.SuccessRate = roundTo(o.SuccessRate, 4)
		o.AvgDurationMs = roundTo(o.AvgDurationMs, 2)
		o.P50Ms = roundTo(o.P50Ms, 2)
		o.P95Ms = roundTo(o.P95Ms, 2)
		o.P99Ms = roundTo(o.P99Ms, 2)
		o.RPS = roundRPS(o.RPS)
		result = append(result, o)
	}
	if result == nil {
		result = []apm.OperationStats{}
	}
	return result, rows.Err()
}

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

// timeSharePct 下游时长之和占调用方服务端时长之和的百分比（0–100，保留一位小数）；调用方没有服务端时长时为 0
func timeSharePct(childNs, ownNs float64) float64 {
	if ownNs <= 0 {
		return 0
	}
	return roundTo(math.Min(100, childNs/ownNs*100), 1)
}

// HTTP 状态码分布、数据库操作统计一次最多几行
const (
	maxHTTPStatsRows = 2000
	maxDBStatsRows   = 2000
)

// httpStatsQuery 一个服务收到的请求按状态码、方法、操作名计数
func httpStatsQuery(whereClause string) string {
	return fmt.Sprintf(`
		SELECT toInt32OrZero(`+httpStatusExpr()+`) AS statusCode,
		       `+spanAttrExpr(apm.AttrHTTPMethod)+` AS method,
		       `+operationExpr()+` AS operation,
		       count() AS cnt
		FROM otel_traces
		WHERE %s
		GROUP BY statusCode, method, operation
		ORDER BY statusCode, method, operation
		LIMIT %d
	`, whereClause, maxHTTPStatsRows)
}

// dbStatsQuery 一个服务调数据库按系统、库、操作、表统计
func dbStatsQuery(whereClause string) string {
	return fmt.Sprintf(`
		SELECT `+spanAttrExpr(apm.AttrDBSystem)+` AS dbSystem,
		       `+spanAttrExpr(apm.AttrDBNamespace)+` AS dbName,
		       `+spanAttrExpr(apm.AttrDBOperation)+` AS operation,
		       `+spanAttrExpr(apm.AttrDBCollection)+` AS tableName,
		       count() AS callCount,
		       avg(Duration) / 1e6 AS avgMs,
		       quantile(0.99)(Duration) / 1e6 AS p99Ms,
		       countIf(StatusCode = `+apm.SQLStatusCodeError+`) / count() AS errorRate
		FROM otel_traces
		WHERE %s
		GROUP BY dbSystem, dbName, operation, tableName
		ORDER BY callCount DESC
		LIMIT %d
	`, whereClause, maxDBStatsRows)
}

// GetHTTPStats 获取 HTTP 状态码分布
func (r *traceRepository) GetHTTPStats(ctx context.Context, service string, scope apm.ServiceScope, since time.Duration, startTime, endTime string) ([]apm.HTTPStats, error) {
	skips := newScanSkips("GetHTTPStats")
	defer skips.report()
	timeConds, timeArgs := traceTimeCondition("Timestamp", since, startTime, endTime)

	svcConds, args := serviceEnvCond(service, scope.Namespace, scope.Env)
	whereClause := strings.Join(append([]string{"SpanKind = " + apm.SQLSpanKindServer, httpStatusExpr() + " != ''"}, append(svcConds, timeConds...)...), " AND ")
	args = append(args, timeArgs...)
	query := httpStatsQuery(whereClause)
	rows, err := r.client.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("get http stats: %w", err)
	}
	defer rows.Close()

	var result []apm.HTTPStats
	for rows.Next() {
		var s apm.HTTPStats
		if err := rows.Scan(&s.StatusCode, &s.Method, &s.Operation, &s.Count); err != nil {
			skips.add(err)
			continue
		}
		result = append(result, s)
	}
	if result == nil {
		result = []apm.HTTPStats{}
	}
	return result, rows.Err()
}

// GetDBStats 获取数据库操作统计
func (r *traceRepository) GetDBStats(ctx context.Context, service string, scope apm.ServiceScope, since time.Duration, startTime, endTime string) ([]apm.DBOperationStats, error) {
	skips := newScanSkips("GetDBStats")
	defer skips.report()
	timeConds, timeArgs := traceTimeCondition("Timestamp", since, startTime, endTime)

	svcConds, args := serviceEnvCond(service, scope.Namespace, scope.Env)
	whereClause := strings.Join(append([]string{"SpanKind = " + apm.SQLSpanKindClient, spanAttrExpr(apm.AttrDBSystem) + " != ''"}, append(svcConds, timeConds...)...), " AND ")
	args = append(args, timeArgs...)
	query := dbStatsQuery(whereClause)
	rows, err := r.client.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("get db stats: %w", err)
	}
	defer rows.Close()

	var result []apm.DBOperationStats
	for rows.Next() {
		var s apm.DBOperationStats
		if err := rows.Scan(&s.DBSystem, &s.DBName, &s.Operation, &s.Table, &s.CallCount, &s.AvgMs, &s.P99Ms, &s.ErrorRate); err != nil {
			skips.add(err)
			continue
		}
		s.AvgMs = roundTo(s.AvgMs, 2)
		s.P99Ms = roundTo(s.P99Ms, 2)
		s.ErrorRate = roundTo(s.ErrorRate, 4)
		result = append(result, s)
	}
	if result == nil {
		result = []apm.DBOperationStats{}
	}
	return result, rows.Err()
}

// maxServiceSeriesPoints 一个服务的曲线最多读多少个桶；maxServicesSeriesRows 各服务的曲线一共最多读多少行
const (
	maxServiceSeriesPoints = command.MaxHistoryBuckets
	maxServicesSeriesRows  = 6000
)

// detailSeriesStep 服务详情曲线的桶长（秒）：随范围变粗，60–180 个点
func detailSeriesStep(sec int64) int64 {
	switch {
	case sec <= 3600:
		return 60
	case sec <= 21600:
		return 300
	case sec <= 86400:
		return 900
	case sec <= 604800:
		return 3600
	default:
		return 14400
	}
}

// listSeriesSteps 服务列表迷你曲线可取的桶长（秒）：取整的分钟、小时，页面写得出「每点 6 小时」
var listSeriesSteps = []int64{60, 120, 300, 600, 900, 1800, 3600, 7200, 10800, 21600, 43200, 86400}

// listSeriesStep 服务列表迷你曲线的桶长（秒）：不少于范围的 1/30（不超过约 30 个点）的最短一档
func listSeriesStep(sec int64) int64 {
	for _, step := range listSeriesSteps {
		if step*30 >= sec {
			return step
		}
	}
	return listSeriesSteps[len(listSeriesSteps)-1]
}

// seriesBounds 时间窗的起止：给了起止时刻时照用，否则到 now 为止 since 那么长
func seriesBounds(since time.Duration, startTime, endTime string, now time.Time) (time.Time, time.Time) {
	if startTime != "" && endTime != "" {
		if startT, err := time.Parse(time.RFC3339Nano, startTime); err == nil {
			if endT, err := time.Parse(time.RFC3339Nano, endTime); err == nil {
				return startT, endT
			}
		}
	}
	return now.Add(-time.Duration(sinceSeconds(since)) * time.Second), now
}

// bucketSeconds 一个桶在 [from, to] 里实际覆盖的秒数（至少 1 秒）：每秒请求数的分母
func bucketSeconds(bucket time.Time, step int64, from, to time.Time) float64 {
	lo, hi := bucket, bucket.Add(time.Duration(step)*time.Second)
	if from.After(lo) {
		lo = from
	}
	if to.Before(hi) {
		hi = to
	}
	if s := hi.Sub(lo).Seconds(); s > 1 {
		return s
	}
	return 1
}

// GetServiceTimeSeries 一个服务按时间桶的统计（ClickHouse 按需聚合）：桶长随范围变粗（detailSeriesStep），
// 每个点是那一桶里的请求
func (r *traceRepository) GetServiceTimeSeries(ctx context.Context, service string, scope apm.ServiceScope, since time.Duration, startTime, endTime string, stepSeconds int64) (*apm.ServiceTimeSeries, error) {
	skips := newScanSkips("GetServiceTimeSeries")
	defer skips.report()
	step := detailSeriesStep(traceTimeSec(since, startTime, endTime))
	if stepSeconds > 0 { // 调用方指定格宽（按事件的时间轴取历史时与它的格对齐）
		step = stepSeconds
	}
	from, to := seriesBounds(since, startTime, endTime, time.Now())
	timeConds, timeArgs := traceTimeCondition("Timestamp", since, startTime, endTime)
	conds, args := serviceEnvCond(service, scope.Namespace, scope.Env)
	conds = append(conds, timeConds...)
	args = append(args, timeArgs...)

	query := fmt.Sprintf(`
		SELECT toStartOfInterval(Timestamp, INTERVAL %d SECOND) AS bucket,
		       count() AS n,
		       1 - countIf(`+serverFailureCond()+`) / count() AS successRate,
		       avg(Duration) / 1e6 AS avgMs,
		       quantiles(0.5, 0.95, 0.99)(Duration) AS qs,
		       qs[1] / 1e6 AS p50Ms,
		       qs[2] / 1e6 AS p95Ms,
		       qs[3] / 1e6 AS p99Ms,
		       countIf(`+serverFailureCond()+`) AS errorCount
		FROM otel_traces
		WHERE SpanKind = `+apm.SQLSpanKindServer+`
		  AND %s
		GROUP BY bucket
		ORDER BY bucket DESC
		LIMIT %d
	`, step, strings.Join(conds, " AND "), maxServiceSeriesPoints)

	rows, err := r.client.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("get service time series: %w", err)
	}
	defer rows.Close()

	out := &apm.ServiceTimeSeries{Service: service, Namespace: scope.Namespace, StepSeconds: step, Points: []apm.TimePoint{}}
	if scope.Env != nil {
		out.Environment = *scope.Env
	}
	for rows.Next() {
		var pt apm.TimePoint
		var n uint64
		var qs []float64
		if err := rows.Scan(&pt.Timestamp, &n, &pt.SuccessRate, &pt.AvgMs, &qs, &pt.P50Ms, &pt.P95Ms, &pt.P99Ms, &pt.ErrorCount); err != nil {
			skips.add(err)
			continue
		}
		pt.RPS = roundRPS(float64(n) / bucketSeconds(pt.Timestamp, step, from, to))
		pt.SuccessRate = roundTo(pt.SuccessRate, 4)
		pt.AvgMs = roundTo(pt.AvgMs, 2)
		pt.P50Ms = roundTo(pt.P50Ms, 2)
		pt.P95Ms = roundTo(pt.P95Ms, 2)
		pt.P99Ms = roundTo(pt.P99Ms, 2)
		out.Points = append(out.Points, pt)
	}
	// 按时间倒序取（截断时留下最新的），给出去时从早到晚
	slices.Reverse(out.Points)
	return out, rows.Err()
}

// servicesSeriesQuery 各服务按时间桶的请求数、成功率、P95（一条查询，按服务、命名空间、环境、桶分组）
func servicesSeriesQuery(step int64, timeConds []string) string {
	return fmt.Sprintf(`
		SELECT ServiceName, `+serviceNamespaceExpr("")+` AS ns, `+envExpr("")+` AS env,
		       toStartOfInterval(Timestamp, INTERVAL %d SECOND) AS bucket,
		       count() AS n,
		       1 - countIf(`+serverFailureCond()+`) / count() AS successRate,
		       quantile(0.95)(Duration) / 1e6 AS p95Ms
		FROM otel_traces
		WHERE SpanKind = `+apm.SQLSpanKindServer+`
		  AND %s
		GROUP BY ServiceName, ns, env, bucket
		ORDER BY ServiceName, ns, env, bucket
		LIMIT %d
	`, step, strings.Join(timeConds, " AND "), maxServicesSeriesRows+1)
}

// ListServicesTimeSeries 各服务按时间桶的统计（服务列表的迷你曲线，约 30 个点）；行数到了上限时去掉最后一个（可能不全的）服务并标 Truncated
func (r *traceRepository) ListServicesTimeSeries(ctx context.Context, since time.Duration, startTime, endTime string) (*apm.ServicesTimeSeries, error) {
	skips := newScanSkips("ListServicesTimeSeries")
	defer skips.report()
	step := listSeriesStep(traceTimeSec(since, startTime, endTime))
	from, to := seriesBounds(since, startTime, endTime, time.Now())
	conds, args := traceTimeCondition("Timestamp", since, startTime, endTime)
	rows, err := r.client.Query(ctx, servicesSeriesQuery(step, conds), args...)
	if err != nil {
		return nil, fmt.Errorf("list services time series: %w", err)
	}
	defer rows.Close()

	out := &apm.ServicesTimeSeries{StepSeconds: step, Services: []apm.ServiceTimeSeries{}}
	n := 0
	for rows.Next() {
		n++
		if n > maxServicesSeriesRows {
			out.Truncated = true
			break
		}
		var name, ns, env string
		var pt apm.TimePoint
		var count uint64
		if err := rows.Scan(&name, &ns, &env, &pt.Timestamp, &count, &pt.SuccessRate, &pt.P95Ms); err != nil {
			skips.add(err)
			continue
		}
		pt.RPS = roundRPS(float64(count) / bucketSeconds(pt.Timestamp, step, from, to))
		pt.SuccessRate = roundTo(pt.SuccessRate, 4)
		pt.P95Ms = roundTo(pt.P95Ms, 2)
		if k := len(out.Services); k == 0 || out.Services[k-1].Service != name || out.Services[k-1].Namespace != ns || out.Services[k-1].Environment != env {
			out.Services = append(out.Services, apm.ServiceTimeSeries{Service: name, Namespace: ns, Environment: env, StepSeconds: step, Points: []apm.TimePoint{}})
		}
		last := &out.Services[len(out.Services)-1]
		last.Points = append(last.Points, pt)
	}
	if out.Truncated && len(out.Services) > 0 {
		out.Services = out.Services[:len(out.Services)-1]
	}
	return out, rows.Err()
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
