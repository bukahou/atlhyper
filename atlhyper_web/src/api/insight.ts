/**
 * 每页顶上那句结论（GET /api/v2/insights/{scope}）。只有代码与参数，句子模板在 i18n（t.ui.insight）。类型由 api/openapi.yaml 生成。
 */
import type { components } from "@/types/api.gen";
import { get } from "./request";

export type Insight = components["schemas"]["Insight"];
export type InsightPhrase = components["schemas"]["InsightPhrase"];
export type InsightCode = components["schemas"]["InsightCode"];
export type InsightAction = components["schemas"]["InsightAction"];

/** 已经有规则的 scope */
export type InsightScope = "infra" | "node" | "resource" | "services" | "service" | "map" | "logs" | "traces" | "incidents";

export function getInsight(scope: InsightScope, clusterId: string, key?: string, signal?: AbortSignal) {
  return get<Insight>(`/api/v2/insights/${scope}`, { cluster_id: clusterId, ...(key ? { key } : {}) }, signal);
}
