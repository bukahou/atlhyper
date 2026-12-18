/**
 * 接入体检：Agent 每 10 分钟自查一次服务按 OpenTelemetry 语义约定报了哪些属性与指标，后端判定。类型由 api/openapi.yaml 生成。
 */
import type { components } from "@/types/api.gen";
import { get, post } from "./request";

export type ConformanceView = components["schemas"]["ConformanceView"];
export type ConformanceItem = components["schemas"]["ConformanceItem"];
export type ConformanceNote = components["schemas"]["ConformanceNote"];
export type ConformanceListView = components["schemas"]["ConformanceListView"];
export type ConformanceRow = components["schemas"]["ConformanceRow"];

export async function getServiceConformance(clusterId: string, namespace: string, name: string, env?: string, signal?: AbortSignal): Promise<ConformanceView> {
  const path = `/api/v2/observe/services/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}/conformance`;
  // env：与服务详情同一个环境（空串 = 未标环境）；不给 = 后端定
  return (await get<ConformanceView>(path, { cluster_id: clusterId, ...(env !== undefined ? { env } : {}) }, signal)).data;
}

export async function getConformanceList(clusterId: string, signal?: AbortSignal): Promise<ConformanceListView> {
  return (await get<ConformanceListView>("/api/v2/observe/conformance", { cluster_id: clusterId }, signal)).data;
}

/** 立刻重查：让 Agent 现查这个服务，返回与体检卡同形的结果（同一服务 1 分钟一次，超了 429 rate_limited） */
export async function recheckServiceConformance(clusterId: string, namespace: string, name: string, env?: string): Promise<ConformanceView> {
  const query = new URLSearchParams({ cluster_id: clusterId, ...(env !== undefined ? { env } : {}) });
  const path = `/api/v2/observe/services/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}/conformance/recheck?${query.toString()}`;
  return (await post<ConformanceView>(path)).data;
}
