// Package query ClickHouse 按需查询仓库实现
package query

import (
	"context"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/atlhyper_agent_v2/sdk"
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
