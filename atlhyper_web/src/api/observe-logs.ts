/**
 * Logs 信号域 API
 */

import { get, post } from "./request";
import type { components } from "@/types/api.gen";
import type { ObserveResponse } from "./observe-common";
import type { LogEntry, LogFacets, LogHistogramResult } from "@/types/model/log";

/** 日志查询结果（不含 histogram）：一页，带这一页的时间窗与下一页的 offset */
export interface LogQueryResponse {
  logs: LogEntry[];
  total: number;
  facets: LogFacets;
  window: { from: string; to: string } | null;
  nextOffset: number | null;
  maxRows: number;
  containerLogs?: number;
}

/** 查询日志 (POST) */
export function queryLogs(params: {
  cluster_id: string;
  query?: string;
  service?: string;
  namespace?: string;
  env?: string;
  env_group?: string;
  level?: string;
  scope?: string;
  trace_id?: string;
  span_id?: string;
  kind?: "app" | "container";
    limit?: number;
  offset?: number;
  since?: string;
  start_time?: string;
  end_time?: string;
}, signal?: AbortSignal) {
  return post<ObserveResponse<LogQueryResponse>>("/api/v2/observe/logs/query", params satisfies components["schemas"]["LogQueryRequest"], signal);
}

/** 查询日志直方图 (GET, ClickHouse 聚合) */
export function getLogsHistogram(params: {
  cluster_id: string;
  since?: string;
  service?: string;
  namespace?: string;
  env?: string;
  env_group?: string;
  level?: string;
  scope?: string;
  query?: string;
  kind?: "app" | "container";
  start_time?: string;
  end_time?: string;
}, signal?: AbortSignal) {
  return get<ObserveResponse<LogHistogramResult>>("/api/v2/observe/logs/histogram", params, signal);
}
