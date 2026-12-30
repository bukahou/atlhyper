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

// ── G5 接线（2026-08-29 能力盘点）────────────────────────────
// 快照级全局摘要，与 query/facets 的「当前过滤窗口」口径不同：
// latestAt 是日志流新鲜度信号（采集断流时最先体现在这里），
// severityCounts 是未过滤的全局分布（过滤到别处时 ERROR 也不会漏看）。

export interface LogsSummary {
  totalEntries: number;
  severityCounts: Record<string, number>;
  topServices: { service: string; count: number }[];
  /** 这 5 分钟里没有日志时为 null */
  latestAt: string | null;
  /** 按命名空间的条数（同一 5 分钟窗口；旧版 Agent 没有） */
  byNamespace?: { namespace: string; count: number }[] | null;
  /** 数的是哪段时间（快照里每轮数的最近几分钟，后端给） */
  window: { minutes: number; from: string; to: string };
}

/** 日志摘要（快照里最近 5 分钟；只有计数，0 级可看） */
export function getLogsSummary(clusterId: string, signal?: AbortSignal) {
  return get<ObserveResponse<LogsSummary>>("/api/v2/observe/logs/summary", { cluster_id: clusterId }, signal);
}
