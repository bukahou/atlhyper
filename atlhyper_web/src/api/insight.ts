/**
 * 每页顶上那句结论（GET /api/v2/insights/{scope}）。只有代码与参数，句子模板在 i18n（t.ui.insight）。类型由 api/openapi.yaml 生成。
 */
import type { components, operations } from "@/types/api.gen";
import { get } from "./request";

export type Insight = components["schemas"]["Insight"];
export type InsightPhrase = components["schemas"]["InsightPhrase"];
export type InsightCode = components["schemas"]["InsightCode"];
export type InsightAction = components["schemas"]["InsightAction"];

/** 已经有规则的 scope */
export type InsightScope =
  | "infra"
  | "node"
  | "resource"
  | "services"
  | "service"
  | "map"
  | "logs"
  | "traces"
  | "trace"
  | "incidents"
  | "slo"
  | "slo.domain"
  | "capacity"
  | "errors";

/** window 只有 slo.domain 用（与 SLO 页同一个统计窗口） */
/** 顶栏的时间（日志、链路、服务、依赖图、错误几页的结论用）：相对范围 since，或绝对范围 from / to */
export interface InsightRange {
  since?: string;
  from?: string;
  to?: string;
}

/** 错误页的结论与列表同样按服务、类别筛 */
export type ErrorsInsightFilter = NonNullable<operations["getErrorsInsight"]["parameters"]["query"]>;
type LogsInsightFilter = NonNullable<operations["getLogsInsight"]["parameters"]["query"]>;
/** 错误页：服务（及其命名空间）、类别、环境；服务详情：环境（与详情同一个；空串 = 未标环境）；日志页另带级别与关键词（与柱图同一组） */
export type InsightFilter = Pick<ErrorsInsightFilter, "service" | "class" | "namespace"> & Pick<LogsInsightFilter, "level" | "query"> & { env?: string; /** 与最上面选的同一组环境；空串 = 全部 */ env_group?: string };

/** 「全部环境」不带 env_group */
function withoutEmptyGroup({ env_group, ...rest }: InsightFilter = {}): InsightFilter {
  return env_group ? { ...rest, env_group } : rest;
}

export function getInsight(
  scope: InsightScope,
  clusterId: string,
  key?: string,
  signal?: AbortSignal,
  window?: string,
  range?: InsightRange,
  filter?: InsightFilter,
) {
  return get<Insight>(
    `/api/v2/insights/${scope}`,
    { cluster_id: clusterId, ...(key ? { key } : {}), ...(window ? { window } : {}), ...(range ?? {}), ...withoutEmptyGroup(filter) },
    signal,
  );
}

/** 总览简报（GET /api/v2/overview/brief）：状态、标题与正文、建议的问题、四个数与共用时间轴，都是代码 + 参数 */
export type OverviewBrief = components["schemas"]["OverviewBrief"];
export type BriefKPI = components["schemas"]["BriefKPI"];

/** tz 是看的人的设备时区：「最近 7 天」按它的日历切（与事件页的汇总同一个） */
export async function getOverviewBrief(clusterId: string, tz: string, signal?: AbortSignal): Promise<OverviewBrief> {
  return (await get<OverviewBrief>("/api/v2/overview/brief", { cluster_id: clusterId, tz }, signal)).data;
}

/** 事件页那句结论：带看的人的设备时区（与事件页的汇总同一个 tz，「最近 7 天」按它切） */
export function getIncidentsInsight(clusterId: string, tz: string, signal?: AbortSignal) {
  return get<Insight>("/api/v2/insights/incidents", { cluster_id: clusterId, tz }, signal);
}
