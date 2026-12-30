/**
 * APM (Traces) 信号域 API
 *
 * 读函数的最后一个参数是可选的 AbortSignal，用于取消请求。
 */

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
  /** 没选服务时列的是哪一种：有问题的 / 都没有问题时最慢的；别的时候为空串 */
  pick: "" | "problems" | "slowest";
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
    problems?: boolean;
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

/** 链路页顶上的四个数（某个服务在这个时间窗的请求数、出错占比、P95、最慢的一段）。类型由 api/openapi.yaml 生成 */
export type TraceOverview = import("@/types/api.gen").components["schemas"]["TraceOverview"];

export function getTracesOverview(clusterId: string, service: string, envGroup: string, range: TraceTimeRangeQuery, signal?: AbortSignal) {
  return get<TraceOverview>("/api/v2/observe/traces/overview", { cluster_id: clusterId, ...(service ? { service } : {}), ...(envGroup ? { env_group: envGroup } : {}), ...range }, signal);
}
