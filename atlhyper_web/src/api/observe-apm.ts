/**
 * APM (Traces) 信号域 API
 *
 * 读函数的最后一个参数是可选的 AbortSignal，用于取消请求。
 */

import type { components, operations } from "@/types/api.gen";
import { historySpanParams, type HistorySpan } from "./node-metrics";
import { get } from "./request";
import type { ObserveResponse } from "./observe-common";
import type { TraceSummary, TraceDetailView, APMServiceSeriesResponse, CorrelationResult } from "@/types/model/apm";

/** 时间范围的查询参数：相对范围传 time_range（如 "1h"），绝对范围传起止时间（ISO） */
export interface TraceTimeRangeQuery {
  time_range?: string;
  start_time?: string;
  end_time?: string;
}

/** 链路列表：快照直读与经指令通道都是 { traces, total } */
export interface TraceListPayload {
  traces: TraceSummary[];
  total: number;
}

/** 查询 Trace 列表 */
export function getTracesList(
  clusterId: string,
  params?: TraceTimeRangeQuery & {
    service?: string;
    namespace?: string;
    env?: string;
    env_group?: string;
    operation?: string;
    min_duration?: string;
    max_duration?: string;
    limit?: number;
    offset?: number;
    status_code?: string;
    method?: string;
    sort?: string;
  },
  signal?: AbortSignal,
) {
  return get<ObserveResponse<TraceListPayload>>("/api/v2/observe/traces", { cluster_id: clusterId, ...params }, signal);
}

/** 服务时序的范围：namespace 不给 = 不分命名空间；env 不给 = 全部环境，空串 = 未标环境 */
export interface ServiceSeriesScope {
  namespace?: string;
  env?: string;
}

/** 获取服务时序趋势（按时间桶，经 Agent 查） */
export function getAPMServiceSeries(clusterId: string, serviceName: string, minutes?: number, scope: ServiceSeriesScope = {}, signal?: AbortSignal) {
  return get<ObserveResponse<APMServiceSeriesResponse>>(
    `/api/v2/observe/traces/services/${encodeURIComponent(serviceName)}/series`,
    {
      cluster_id: clusterId,
      ...(minutes ? { minutes: String(minutes) } : {}),
      ...(scope.namespace ? { namespace: scope.namespace } : {}),
      ...(scope.env !== undefined ? { env: scope.env } : {}),
    },
    signal,
  );
}

/** 服务的历史：source 为 stored 时由主控存着的给（起点早于 8 天），按小时或按天一格，另有整段合起来的 */
export type ServiceHistory = components["schemas"]["APMServiceSeriesResponse"]["data"];

/** 获取服务的历史（最长 1 年） */
export function getServiceHistory(clusterId: string, serviceName: string, span: HistorySpan, scope: ServiceSeriesScope = {}, signal?: AbortSignal) {
  return get<ObserveResponse<ServiceHistory>>(`/api/v2/observe/traces/services/${encodeURIComponent(serviceName)}/series`, { cluster_id: clusterId, ...historySpanParams(span), ...scope }, signal);
}

/** 相关性分析：慢/错请求中显著超标的属性（对齐 ES APM Correlations） */
export function getTracesCorrelations(
  clusterId: string,
  params: TraceTimeRangeQuery & {
    service: string;
    namespace?: string;
    env?: string;
    env_group?: string;
    operation?: string;
    mode: "latency" | "failure";
  },
  signal?: AbortSignal,
) {
  return get<ObserveResponse<CorrelationResult>>(
    "/api/v2/observe/traces/correlations",
    { cluster_id: clusterId, ...params },
    signal,
  );
}

/** 获取 Trace 详情 */
export function getTraceDetail(clusterId: string, traceId: string, signal?: AbortSignal) {
  return get<ObserveResponse<TraceDetailView>>(
    `/api/v2/observe/traces/${encodeURIComponent(traceId)}`,
    { cluster_id: clusterId },
    signal,
  );
}

type Query<K extends keyof operations> = Omit<NonNullable<operations[K]["parameters"]["query"]>, "cluster_id">;

/** 链路页的接口清单、一个接口的耗时分布与它的几个请求。类型由 api/openapi.yaml 生成 */
export type TraceOperations = components["schemas"]["TraceOperations"];
export type TraceOperation = components["schemas"]["TraceOperation"];
export type OperationLatency = components["schemas"]["OperationLatency"];
export type OperationRequests = components["schemas"]["OperationRequests"];
export type OperationRequest = components["schemas"]["OperationRequest"];

export function getTraceOperations(clusterId: string, params: Query<"listTraceOperations">, signal?: AbortSignal) {
  return get<TraceOperations>("/api/v2/observe/traces/operations", { cluster_id: clusterId, ...params }, signal);
}

export function getOperationLatency(clusterId: string, params: Query<"getOperationLatency">, signal?: AbortSignal) {
  return get<OperationLatency>("/api/v2/observe/traces/operations/latency", { cluster_id: clusterId, ...params }, signal);
}

export function getOperationRequests(clusterId: string, params: Query<"listOperationRequests">, signal?: AbortSignal) {
  return get<OperationRequests>("/api/v2/observe/traces/operations/requests", { cluster_id: clusterId, ...params }, signal);
}
