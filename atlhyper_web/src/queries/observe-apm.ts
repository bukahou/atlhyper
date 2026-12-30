/**
 * 链路页（APM）的取数描述
 *
 * 三层下钻各用各的查询，哪一层显示就只有哪一层的组件在用它们：
 * - 服务列表层：服务列表 + 拓扑
 * - 服务详情层：操作统计 + 拓扑 + 该服务的趋势 / 状态码 / 数据库统计 / 链路列表 / 相关性
 * - 链路详情层：样本序列 + 链路详情
 *
 * 需要 traces.read 的查询（链路列表、详情、相关性）把「有没有权限」作为参数传进来，
 * 调用方用 useSessionReady() && useCan()("traces.read") 得到。
 *
 * 时间范围用 TimeRangeParams：相对范围只有描述（"1h"），由后端在收到请求时换算起止时间。
 */
import { keepPreviousData, queryOptions } from "@tanstack/react-query";
import { getCorrelations, getServiceTimeSeries, getOperationLatency, getOperationRequests, getTraceDetail, getTraceOperations, queryTraces } from "./apm-fetch";
import type { TimeRangeParams } from "@/lib/time-range";
import type { ServiceSeriesScope } from "@/api/observe-apm";
import type { CorrelationSubject, DurationSlice, OperationSort, OperationSubject, TraceFilter } from "@/types/observe-query";
import { apmKeys } from "./keys";
import { REFRESH } from "./refresh";
import { withFields } from "@/lib/unreadable";

// ============================================================
// 服务详情层：某一个服务的数据
// ============================================================

/** 服务的时序趋势（延迟 / 吞吐 / 错误数）；scope 限定命名空间与环境（不给 = 不分命名空间、全部环境） */
export function apmServiceSeriesQuery(clusterId: string, serviceName: string, range: TimeRangeParams, scope: ServiceSeriesScope = {}) {
  return queryOptions({
    queryKey: apmKeys.serviceSeries(clusterId, serviceName, range, scope),
    queryFn: ({ signal }) => getServiceTimeSeries(clusterId, serviceName, range, scope, signal),
    enabled: clusterId !== "" && serviceName !== "",
  });
}

/** 链路列表（服务的全部链路、按状态码筛出的链路）。内容级数据，需要 traces.read */
export function apmTracesQuery(clusterId: string, filter: TraceFilter, range: TimeRangeParams, canReadTraces: boolean) {
  return queryOptions({
    queryKey: apmKeys.traces(clusterId, filter, range),
    queryFn: ({ signal }) => queryTraces(clusterId, filter, range, signal),
    enabled: clusterId !== "" && canReadTraces,
  });
}

/** 相关性分析：慢 / 错的请求里什么属性显著超标。读的是链路属性，需要 traces.read */
export function apmCorrelationsQuery(
  clusterId: string,
  subject: CorrelationSubject,
  range: TimeRangeParams,
  canReadTraces: boolean,
) {
  return queryOptions({
    queryKey: apmKeys.correlations(clusterId, subject, range),
    queryFn: ({ signal }) => getCorrelations(clusterId, subject, range, signal),
    enabled: clusterId !== "" && subject.serviceName !== "" && canReadTraces,
  });
}

/**
 * 链路详情（全部 span）。内容级数据，需要 traces.read。
 *
 * 链路是已经发生的历史数据，取到后不自动重取 —— 过了保留期的链路重取只会失败。
 * 用户点页头的刷新时仍会重取。
 */
export function apmTraceDetailQuery(clusterId: string, traceId: string, canReadTraces: boolean) {
  return queryOptions({
    queryKey: apmKeys.traceDetail(clusterId, traceId),
    queryFn: ({ signal }) => getTraceDetail(clusterId, traceId, signal),
    staleTime: Infinity,
    enabled: clusterId !== "" && traceId !== "" && canReadTraces,
  });
}

/** 接口清单（只有汇总，0 级可看）；envGroup：看哪一组环境（空串 = 全部；null = 还不知道，先不取）。换一列排时先留着原来的 */
export function traceOperationsQuery(clusterId: string, envGroup: string | null, sort: OperationSort, range: TimeRangeParams) {
  return queryOptions({
    queryKey: apmKeys.operations(clusterId, envGroup, sort, range),
    queryFn: async ({ signal }) => withFields(await getTraceOperations(clusterId, envGroup ?? "", sort, range, signal), "operations", "services", "window"),
    placeholderData: keepPreviousData,
    refetchInterval: REFRESH.moderate,
    staleTime: REFRESH.moderate,
    enabled: clusterId !== "" && envGroup !== null,
  });
}

/** 点开的那个接口的耗时分布（只有汇总，0 级可看）。点开时取一次，不跟着定时刷新：图上点着的那一根不会自己变 */
export function operationLatencyQuery(clusterId: string, operation: OperationSubject, range: TimeRangeParams) {
  return queryOptions({
    queryKey: apmKeys.operationLatency(clusterId, operation, range),
    queryFn: async ({ signal }) => withFields(await getOperationLatency(clusterId, operation, range, signal), "bars"),
    staleTime: REFRESH.moderate,
    enabled: clusterId !== "",
  });
}

/** 点开的那个接口最慢的、失败的几个请求；slice：点了一根柱子，只要那一段的。带着链路编号，要 traces.read */
export function operationRequestsQuery(clusterId: string, operation: OperationSubject, slice: DurationSlice | null, range: TimeRangeParams, canReadTraces: boolean) {
  return queryOptions({
    queryKey: apmKeys.operationRequests(clusterId, operation, slice, range),
    queryFn: async ({ signal }) => withFields(await getOperationRequests(clusterId, operation, slice, range, signal), "slowest", "failed"),
    staleTime: REFRESH.moderate,
    enabled: clusterId !== "" && canReadTraces,
  });
}
