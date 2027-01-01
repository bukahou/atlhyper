package query

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_station/repository"
	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/common/logger"
	"AtlHyper/model/apm"

	"golang.org/x/sync/errgroup"
)

// trace_error_groups.go — 错误合并（S4）
//
// 同一种错误 = 服务（服务名、命名空间、环境）+ 错误类型 + 出错的操作 + 调的是谁。错误类型取 span 上第一个异常事件的 exception.type，
// 没有时取同一段日志记录里的（TraceId + SpanId 相同、带 exception.*、WARN 及以上；errorLogsSubquery，按 TraceId, SpanId 聚合后
// LEFT JOIN），都没有为空串。样例的消息、堆栈、源码位置同样先事件后日志。操作与对端按 apm.OperationOf / apm.PeerOf 的规则
// （operation.go 的 SQL 写法）：调用别人的段不再都叫 HTTP POST，路径里的编号折叠。⛔ 不按错误信息的文字归并（信息里有编号、地址）。
//
// EventTypesOnly 时错误类型只认 span 事件（第 4 版的分法）：按拆之前那一种（异常类型为空）查次数时用。
//
// dev / prod 共用 ClickHouse：每条查询都带时间范围（[From, To)）与 LIMIT，只看 StatusCode = Error 的 span；
// 日志子查询同样带时间范围与 LIMIT，只取带异常属性、带 SpanId 的行。

// 各查询的行数上限
const (
	errorGroupsMaxLimit     = 500   // 最多几种
	errorSeriesRowLimit     = 50000 // 分桶次数：种数 × 桶数
	errorSampleRowLimit     = 5000  // 样例：种数 × 每种条数
	errorBaselineRowLimit   = 5000  // 过去同一时段
	errorRequestsRowLimit   = 1000  // 各服务的入口请求数
	errorDimensionsPerField = 5     // 每个维度取前几个值
	errorDimensionsRowLimit = 50
	// errorLogsRowLimit 日志子查询最多取几段（带异常的段数）：超过时多出来的段按没有日志里的异常算
	errorLogsRowLimit = 20000
	// errorLogsLag 日志子查询的时间范围往后多放这么久：段的时间是开始时间，记异常的日志在段结束前后才写
	errorLogsLag = time.Minute
	// sampleRootMargin 认样例请求的根时，时间范围前后各放宽多少（根那一段比出错的那一段早开始、晚结束）
	sampleRootMargin = 10 * time.Minute
	// errorGroupsParallel 分组之后的几条查询同时跑几条
	errorGroupsParallel = 2
)

// GetErrorGroups 分组计数，按需再取分桶次数、样例、过去同一时段、各服务的请求数、分布
func (r *traceRepository) GetErrorGroups(ctx context.Context, q repository.ErrorGroupsQuery) (*apm.ErrorGroupsResult, error) {
	if !q.From.Before(q.To) {
		return nil, fmt.Errorf("error groups: from 要早于 to")
	}
	step := apm.ErrorGroupStep(q.To.Sub(q.From))
	if q.StepSeconds > 0 {
		step = q.StepSeconds
	}
	from := q.From.UTC().Truncate(time.Duration(step) * time.Second)
	to := q.To.UTC()
	limit := q.Limit
	if limit <= 0 || limit > errorGroupsMaxLimit {
		limit = errorGroupsMaxLimit
	}
	samples := q.Samples
	if samples <= 0 {
		samples = 1
	}
	out := &apm.ErrorGroupsResult{
		From: from, To: to, StepSeconds: step,
		Groups: []apm.ErrorGroupStat{}, Baseline: []apm.ErrorGroupBaseline{},
		ServiceRequests: map[string]int64{}, ServiceEnvRequests: []apm.ServiceRequestCount{}, Dimensions: []apm.ErrorDimension{},
		Scheme: apm.ErrorGroupScheme,
	}
	if q.EventTypesOnly {
		out.Scheme = apm.ErrorGroupEventTypeScheme
	}
	e := newErrorScope(q, timeRange{from, to}).build()

	groups, truncated, err := r.scanErrorGroups(ctx, e, limit)
	if err != nil {
		return nil, err
	}
	out.Groups, out.Truncated = groups, truncated
	if len(groups) == 0 {
		return out, nil
	}
	index := make(map[apm.ErrorGroupKey]int, len(groups))
	for i := range out.Groups {
		index[out.Groups[i].ErrorGroupKey] = i
	}
	// 分组之后的几条只要已分出的几种：日志子查询只取它们的服务
	services := groupServices(out.Groups)
	scoped := newErrorScope(q, timeRange{from, to})
	scoped.services = services
	e = scoped.build()

	// 分组之后的几样互不相干，两条两条地查（都一起发会占满这个 Agent 的 ClickHouse 名额）
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(errorGroupsParallel)
	if q.Series {
		n := int((to.Sub(from) + time.Duration(step)*time.Second - 1) / (time.Duration(step) * time.Second))
		for i := range out.Groups {
			out.Groups[i].Buckets = make([]int64, n)
		}
		g.Go(func() error {
			return r.scanErrorSeries(gctx, errorSeriesSQL(e, step), e.args, from, step, index, out.Groups)
		})
	}
	g.Go(func() error {
		if err := r.scanErrorSamples(gctx, errorSamplesSQL(e, samples), e.args, index, out.Groups); err != nil {
			return err
		}
		if q.Group {
			r.attachSampleRoots(gctx, out.Groups, from, to)
		}
		return nil
	})
	if q.BaselineDays > 0 {
		out.BaselineDays = q.BaselineDays
		g.Go(func() (err error) {
			bq, bargs := errorBaselineSQL(q, from, to, q.BaselineDays, services)
			out.Baseline, err = r.scanErrorBaseline(gctx, bq, bargs, index)
			return err
		})
	}
	if !q.NoRequests {
		g.Go(func() (err error) {
			out.ServiceRequests, out.ServiceEnvRequests, err = r.scanServiceRequests(gctx, from, to)
			return err
		})
	}
	if q.Group {
		g.Go(func() (err error) {
			out.Dimensions, err = r.scanErrorDimensions(gctx, errorDimensionsSQL(e), e.args)
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	return out, nil
}

// groupServices 分出的几种所在的服务（去重，按出现的先后）
func groupServices(groups []apm.ErrorGroupStat) []string {
	seen := make(map[string]bool, len(groups))
	var out []string
	for _, g := range groups {
		if !seen[g.Service] {
			seen[g.Service] = true
			out = append(out, g.Service)
		}
	}
	return out
}

// sampleRootsSQL 样例请求的根（与链路列表同一个认法，见 rootCandidateCols）：按 TraceId 精确查，带放宽的时间范围与 LIMIT
func sampleRootsSQL(n int) string {
	return fmt.Sprintf(`
		SELECT TraceId, %s
		FROM otel_traces
		WHERE TraceId IN (%s) AND Timestamp >= ? AND Timestamp < ?
		GROUP BY TraceId
		LIMIT %d
	`, rootCandidateCols(), sqlpart.Placeholders(n), n)
}

// attachSampleRoots 给样例写上根请求（只在查单个分组时，样例只有几条）；查不到只是少这一项，不让详情失败
func (r *traceRepository) attachSampleRoots(ctx context.Context, groups []apm.ErrorGroupStat, from, to time.Time) {
	var ids []any
	seen := map[string]bool{}
	for _, g := range groups {
		for _, sm := range g.Samples {
			if !seen[sm.TraceID] {
				seen[sm.TraceID] = true
				ids = append(ids, sm.TraceID)
			}
		}
	}
	if len(ids) == 0 {
		return
	}
	rows, err := r.client.Query(ctx, sampleRootsSQL(len(ids)), append(ids, from.Add(-sampleRootMargin), to.Add(sampleRootMargin))...)
	if err != nil {
		logger.Warn("查样例请求的根失败，样例不写根请求", "err", err)
		return
	}
	defer rows.Close()
	skips := sqlpart.NewScanSkips("errorSampleRoots")
	defer skips.Report()
	type root struct{ service, operation string }
	roots := map[string]root{}
	for rows.Next() {
		var traceID string
		var rc rootColumns
		if err := rows.Scan(append([]any{&traceID}, rc.dest()...)...); err != nil {
			skips.Add(err)
			continue
		}
		svc, op := rc.root()
		roots[traceID] = root{svc, op}
	}
	for gi := range groups {
		for si := range groups[gi].Samples {
			sm := &groups[gi].Samples[si]
			if rt, ok := roots[sm.TraceID]; ok {
				sm.RootService, sm.RootOperation = rt.service, rt.operation
			}
		}
	}
}
