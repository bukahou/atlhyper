package command

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
	logmodel "AtlHyper/model_v3/log"
)

// =============================================================================
// ClickHouse 查询指令处理
// =============================================================================

// parseQuery 解析并校验查询参数：类型不对、缺必填项、取值越界都直接报错，⛔ 不按零值继续
func parseQuery[P command.QueryParams](cmd *command.Command, into P) error {
	if err := command.ParseParams(cmd.Params, into); err != nil {
		return fmt.Errorf("%w: %s 参数格式不对: %v", errInvalidParams, cmd.Action, err)
	}
	if err := into.Validate(); err != nil {
		return fmt.Errorf("%w: %s 参数不合法: %v", errInvalidParams, cmd.Action, err)
	}
	return nil
}

// handleQueryTraces 处理 Trace 查询指令
func (s *commandService) handleQueryTraces(ctx context.Context, cmd *command.Command) (any, error) {
	if s.traceQueryRepo == nil {
		return nil, errClickHouseNotConfigured
	}
	var p command.QueryTracesParams
	if err := parseQuery(cmd, &p); err != nil {
		return nil, err
	}
	start, end := p.StartTime, p.EndTime

	switch p.Action() {
	case command.TraceGenAIUses, command.TraceGenAICalls, command.TraceGenAICall, command.TraceGenAIContent:
		return s.handleGenAIQuery(ctx, p)
	case command.TraceListTraces:
		limit := p.Limit
		if limit == 0 {
			limit = 50
		}
		status := p.StatusCode
		if p.StatusClass != "" { // 与 StatusCode 二选一（Validate 已核对）
			status = p.StatusClass
		}
		return s.traceQueryRepo.ListTraces(ctx, p.Service, p.Scope(), p.Operation, p.MinDurationMs, limit,
			p.SinceOr(5*time.Minute), p.Sort, start, end, status, p.Method)

	case command.TraceListServices:
		return s.traceQueryRepo.ListServices(ctx, p.SinceOr(15*time.Minute), start, end)

	case command.TraceCorrelations:
		mode := p.Mode
		if mode == "" {
			mode = apm.CorrelationModeFailure
		}
		return s.traceQueryRepo.GetTraceCorrelations(ctx, p.Service, p.Scope(), p.Operation, mode, p.SinceOr(60*time.Minute), start, end)

	case command.TraceRequestBreakdown:
		return s.traceQueryRepo.GetRequestBreakdown(ctx, repository.RequestBreakdownQuery{Service: p.Service, Scope: p.Scope(), Operation: p.Operation,
			Since: p.SinceOr(60 * time.Minute), StartTime: start, EndTime: end})

	case command.TraceTopology:
		return s.traceQueryRepo.GetTopology(ctx, p.SinceOr(15*time.Minute), start, end)

	case command.TraceListOperations:
		return s.traceQueryRepo.ListOperations(ctx, p.SinceOr(15*time.Minute), start, end)

	case command.TraceOperationLatency:
		return s.traceQueryRepo.OperationLatency(ctx, p, p.SinceOr(15*time.Minute))

	case command.TraceOperationRequests:
		limit := p.Limit
		if limit == 0 {
			limit = 20
		}
		return s.traceQueryRepo.OperationRequests(ctx, p, limit, p.SinceOr(15*time.Minute))

	case command.TraceHTTPStats:
		return s.traceQueryRepo.GetHTTPStats(ctx, p.Service, p.Scope(), p.SinceOr(15*time.Minute), start, end)

	case command.TraceDBStats:
		return s.traceQueryRepo.GetDBStats(ctx, p.Service, p.Scope(), p.SinceOr(15*time.Minute), start, end)

	case command.TraceErrorGroups:
		from, _ := time.Parse(time.RFC3339Nano, start) // Validate 已核对：error_groups 必有起止
		to, _ := time.Parse(time.RFC3339Nano, end)
		return s.traceQueryRepo.GetErrorGroups(ctx, repository.ErrorGroupsQuery{
			From: from, To: to, Service: p.Service, Namespace: p.Namespace, Env: p.Env, Operation: p.Operation, ErrorType: p.ErrorType, Peer: p.Peer, Class: p.Class, Group: p.Group,
			Series: p.Series, BaselineDays: p.BaselineDays, Samples: p.Samples, Limit: p.Limit, StepSeconds: p.StepSeconds, EventTypesOnly: p.EventTypesOnly,
			NoRequests: p.NoRequests,
		})

	case command.TraceServiceSeries:
		return s.traceQueryRepo.GetServiceTimeSeries(ctx, p.Service, p.Scope(), p.SinceOr(60*time.Minute), start, end, int64(p.StepSeconds))

	case command.TraceEdgeSeries:
		return s.traceQueryRepo.GetEdgeSeries(ctx, p.Namespace, start, end, int64(p.StepSeconds))

	case command.TraceHourStats:
		return s.traceHours(ctx, p.HourStatsParams)

	case command.TraceServicesSeries:
		return s.traceQueryRepo.ListServicesTimeSeries(ctx, p.SinceOr(apm.SnapshotWindow), start, end)
	}
	return nil, fmt.Errorf("unknown trace sub_action: %s", p.SubAction) // Validate 已拦下，走不到
}

// handleGenAIQuery 调用大模型的链路（genai_* 子动作）。默认看最近 24 小时
func (s *commandService) handleGenAIQuery(ctx context.Context, p command.QueryTracesParams) (any, error) {
	if s.genaiQueryRepo == nil {
		return nil, errClickHouseNotConfigured
	}
	opts := repository.GenAIQueryOptions{
		Service: p.Service, Since: p.SinceOr(24 * time.Hour), StartTime: p.StartTime, EndTime: p.EndTime, Limit: p.Limit, TZ: p.TZ,
		Namespace: p.Namespace, Agent: p.Agent, Entry: p.Entry, Env: p.Env,
	}
	switch p.Action() {
	case command.TraceGenAIUses:
		return s.genaiQueryRepo.DailyUsage(ctx, opts)
	case command.TraceGenAICalls:
		return s.genaiQueryRepo.ListCalls(ctx, opts)
	case command.TraceGenAICall:
		return s.genaiQueryRepo.GetCall(ctx, p.TraceID, p.Service, false)
	}
	return s.genaiQueryRepo.GetCall(ctx, p.TraceID, p.Service, true)
}

// handleQueryTraceDetail 处理 Trace 详情查询指令
func (s *commandService) handleQueryTraceDetail(ctx context.Context, cmd *command.Command) (any, error) {
	if s.traceQueryRepo == nil {
		return nil, errClickHouseNotConfigured
	}
	var p command.QueryTraceDetailParams
	if err := parseQuery(cmd, &p); err != nil {
		return nil, err
	}
	return s.traceQueryRepo.GetTraceDetail(ctx, p.TraceID)
}

// handleQueryLogs 处理日志查询指令（通过 sub_action 区分列表/直方图）
//
// 来源 AI 的日志搜索按名单收窄每条的属性（command.NarrowLogEntryForAI），返回去掉的个数；页面（来源 web）原样
func (s *commandService) handleQueryLogs(ctx context.Context, cmd *command.Command) (any, command.Narrowing, error) {
	var narrowed command.Narrowing
	if s.logQueryRepo == nil {
		return nil, narrowed, errClickHouseNotConfigured
	}
	var p command.QueryLogsParams
	if err := parseQuery(cmd, &p); err != nil {
		return nil, narrowed, err
	}
	if p.SubAction == command.LogsHourStats {
		res, err := s.logHours(ctx, p.HourStatsParams)
		return res, narrowed, err
	}
	opts := repository.LogQueryOptions{
		Query:     p.Query,
		Service:   p.Service,
		Namespace: p.Namespace,
		Env:       p.Env,
		EnvGroup:  p.EnvGroup,
		Level:     p.Level,
		Scope:     p.Scope,
		Since:     p.SinceOr(logmodel.DefaultWindow),
		// 测试工具名单的命名空间：查询里就排除，总数与条目都不含
		ExcludeNamespaces: p.HiddenNamespaces,
		AppOnly:           p.Kind == command.LogKindApp,
		ContainerOnly:     p.Kind == command.LogKindContainer,
		StartTime:         p.StartTime,
		EndTime:           p.EndTime,
	}
	if p.SubAction == command.LogsHistogram {
		res, err := s.logQueryRepo.QueryHistogram(ctx, opts)
		return res, narrowed, err
	}
	opts.TraceId = p.TraceID
	opts.SpanId = p.SpanID
	opts.Limit = p.Limit
	if opts.Limit == 0 {
		opts.Limit = 50
	}
	opts.Offset = p.Offset
	res, err := s.logQueryRepo.QueryLogs(ctx, opts)
	if err != nil || res == nil || cmd.Source != command.SourceAI {
		return res, narrowed, err
	}
	ai, dropped := command.NarrowLogsForAI(res)
	narrowed.Attributes = dropped
	return ai, narrowed, nil
}

// handleQueryMachineLogs 外面的机器的日志；没有收窄：每条只有认得的几样，没有别的属性
func (s *commandService) handleQueryMachineLogs(ctx context.Context, cmd *command.Command) (any, error) {
	if s.machineLogs == nil {
		return nil, errClickHouseNotConfigured
	}
	var p command.QueryMachineLogsParams
	if err := parseQuery(cmd, &p); err != nil {
		return nil, err
	}
	return s.machineLogs.QueryMachineLogs(ctx, p)
}

// handleQueryMetrics 处理指标查询指令
func (s *commandService) handleQueryMetrics(ctx context.Context, cmd *command.Command) (any, error) {
	if s.metricsQueryRepo == nil {
		return nil, errClickHouseNotConfigured
	}
	var p command.QueryMetricsParams
	if err := parseQuery(cmd, &p); err != nil {
		return nil, err
	}

	switch p.Action() {
	case command.MetricsListAll:
		return s.metricsQueryRepo.ListAllNodeMetrics(ctx)
	case command.MetricsGetNode:
		return s.metricsQueryRepo.GetNodeMetrics(ctx, p.NodeName)
	case command.MetricsGetSeries:
		return s.metricsQueryRepo.GetNodeMetricsSeries(ctx, p.NodeName, p.Metric, p.SinceOr(30*time.Minute))
	case command.MetricsGetHistory:
		return s.metricsQueryRepo.GetNodeMetricsHistory(ctx, p.NodeName, p.SinceOr(24*time.Hour))
	case command.MetricsProgramUsage:
		from, to := p.Range(time.Now(), time.Hour)
		return s.metricsQueryRepo.ProgramUsage(ctx, p.NodeName, from, to)
	case command.MetricsNodeDiskFullest:
		return s.metricsQueryRepo.GetNodeDiskFullestHistory(ctx, p.NodeName, p.SinceOr(24*time.Hour))
	case command.MetricsSummary:
		return s.metricsQueryRepo.GetMetricsSummary(ctx)
	case command.MetricsCapacityDaily, command.MetricsCapacityUsage:
		if s.capacityQueryRepo == nil {
			return nil, errClickHouseNotConfigured
		}
		since := p.SinceOr(command.MaxCapacitySince)
		if p.Action() == command.MetricsCapacityDaily {
			return s.capacityQueryRepo.CapacityDaily(ctx, since)
		}
		return s.capacityQueryRepo.CapacityUsage(ctx, since)
	case command.MetricsMiddlewareHistory:
		return s.middlewareHistory(ctx, p)
	case command.MetricsGetRuntime:
		if s.runtimeQueryRepo == nil {
			return nil, errClickHouseNotConfigured
		}
		return s.runtimeQueryRepo.GetRuntime(ctx, p.Service, p.Namespace, p.Env, p.SinceOr(time.Hour), p.StartTime, p.EndTime)
	case command.MetricsGetPodSeries, command.MetricsGetWorkloadSeries:
		return s.podSeries(ctx, p)
	case command.MetricsIngressSeries:
		if s.ingressSeriesQueryRepo == nil {
			return nil, errClickHouseNotConfigured
		}
		from, _ := time.Parse(time.RFC3339Nano, p.StartTime) // Validate 已核对：起止成对、格宽合法
		to, _ := time.Parse(time.RFC3339Nano, p.EndTime)
		return s.ingressSeriesQueryRepo.IngressSeries(ctx, from, to, time.Duration(p.StepSeconds)*time.Second)
	case command.MetricsVolumeSeries:
		if s.capacityQueryRepo == nil {
			return nil, errClickHouseNotConfigured
		}
		return s.capacityQueryRepo.VolumeSeries(ctx, p.Namespace, p.PVC, p.SinceOr(command.MaxCapacitySince), time.Duration(p.StepSeconds)*time.Second)
	}
	return nil, fmt.Errorf("unknown metrics sub_action: %s", p.SubAction) // Validate 已拦下，走不到
}

// podSeries Pod 的资源曲线（参数已由 Validate 校验：起止成对、格宽在范围内）
func (s *commandService) podSeries(ctx context.Context, p command.QueryMetricsParams) (any, error) {
	if s.podSeriesQueryRepo == nil {
		return nil, errClickHouseNotConfigured
	}
	start, err := time.Parse(time.RFC3339Nano, p.StartTime)
	if err != nil {
		return nil, fmt.Errorf("%w: start_time: %v", errInvalidParams, err)
	}
	end, err := time.Parse(time.RFC3339Nano, p.EndTime)
	if err != nil {
		return nil, fmt.Errorf("%w: end_time: %v", errInvalidParams, err)
	}
	step := time.Duration(p.StepSeconds) * time.Second
	if p.Action() == command.MetricsGetPodSeries {
		return s.podSeriesQueryRepo.PodSeries(ctx, p.Namespace, p.Pod, p.Metric, start, end, step)
	}
	return s.podSeriesQueryRepo.WorkloadSeries(ctx, p.Namespace, p.Owners, p.Metric, start, end, step)
}

// handleCheckConformance 接入体检现查一个服务名，交回这次的结果
func (s *commandService) handleCheckConformance(ctx context.Context, cmd *command.Command) (any, error) {
	if s.conformance == nil {
		return nil, errClickHouseNotConfigured
	}
	var p command.CheckConformanceParams
	if err := parseQuery(cmd, &p); err != nil {
		return nil, err
	}
	return s.conformance.RecheckService(ctx, p.Service)
}
