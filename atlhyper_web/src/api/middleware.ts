/**
 * 中间件：集群里认得出的数据库与缓存（TiDB、Redis、PostgreSQL、MySQL），与只从链路里看得到的（metrics.read；应用写的地址另要 traces.read，由后端裁）
 */
import type { ChartSpan } from "./node-metrics";
import type { components } from "@/types/api.gen";
import { get } from "./request";

export type MiddlewareList = components["schemas"]["MiddlewareList"];
export type MiddlewareSystem = components["schemas"]["MiddlewareSystem"];
export type MiddlewareInstance = components["schemas"]["MiddlewareInstance"];
export type MiddlewareFinding = components["schemas"]["MiddlewareFinding"];
export type MiddlewareGauge = components["schemas"]["MiddlewareGauge"];
export type MiddlewareUsage = components["schemas"]["MiddlewareUsage"];
export type MiddlewareUser = components["schemas"]["MiddlewareUser"];
export type MiddlewareStorage = components["schemas"]["MiddlewareStorage"];
export type MiddlewareTracesOnly = components["schemas"]["MiddlewareTracesOnly"];
export type MiddlewareIncident = components["schemas"]["MiddlewareIncident"];
export type MiddlewareRef = components["schemas"]["MiddlewareRef"];
export type MiddlewareHistory = components["schemas"]["MiddlewareHistory"];

export const getMiddleware = (clusterId: string, signal?: AbortSignal) => get<MiddlewareList>("/api/v2/observe/middleware", { cluster_id: clusterId }, signal);

/** 一套最近 hours 小时的曲线；id 是清单里的编号 */
export const getMiddlewareHistory = (clusterId: string, id: string, span: ChartSpan, signal?: AbortSignal) =>
  get<MiddlewareHistory>("/api/v2/observe/middleware/history", { cluster_id: clusterId, id, ...span }, signal);
