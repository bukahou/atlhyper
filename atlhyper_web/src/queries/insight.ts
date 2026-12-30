/**
 * 每页顶上那句结论。和那一页的主体数据同权限、同刷新档；集群还没数据时后端 404，页面不显示这一行。
 */
import { queryOptions } from "@tanstack/react-query";
import { type InsightFilter, type InsightRange, getIncidentsInsight, getInsight, getOverviewBrief, type InsightScope } from "@/api/insight";
import { insightKeys } from "./keys";
import type { TimeRangeParams } from "@/lib/time-range";
import { REFRESH } from "./refresh";

export function insightQuery(scope: InsightScope, clusterId: string, key = "", enabled = true, range?: TimeRangeParams, filter?: InsightFilter) {
  // 跟顶栏时间的几页（日志、链路、服务、依赖图、错误）把时间窗带上（后端在快照覆盖不到时按窗口现查）；时间窗进键
  // 错误页另带与列表同样的服务（及命名空间）、类别、环境筛，日志页另带与柱图同一组筛选，服务详情另带与详情同一个环境（进键）
  const r: InsightRange | undefined = range ? (range.since ? { since: range.since } : { from: range.startTime, to: range.endTime }) : undefined;
  const f = filter && (filter.service || filter.class || filter.level || filter.query || filter.env !== undefined || filter.env_group || filter.namespace !== undefined) ? filter : undefined;
  return queryOptions({
    queryKey: f
      ? ([...insightKeys.scope(scope, clusterId, key), r ?? null, f] as const)
      : r
        ? ([...insightKeys.scope(scope, clusterId, key), r] as const)
        : insightKeys.scope(scope, clusterId, key),
    queryFn: async ({ signal }) => (await getInsight(scope, clusterId, key || undefined, signal, undefined, r, f)).data,
    refetchInterval: REFRESH.slow,
    staleTime: REFRESH.slow,
    enabled: enabled && clusterId !== "",
  });
}

/** SLO 入口页那句结论：按各入口的目标窗口算，与页面选的时段无关 */
export function sloInsightQuery(clusterId: string, envGroup: string | null) {
  return queryOptions({
    queryKey: [...insightKeys.scope("slo", clusterId, ""), { envGroup }] as const,
    queryFn: async ({ signal }) => (await getInsight("slo", clusterId, undefined, signal, undefined, undefined, { env_group: envGroup ?? "" })).data,
    refetchInterval: REFRESH.slow,
    staleTime: REFRESH.slow,
    enabled: clusterId !== "" && envGroup !== null,
  });
}

/** SLO 页选中的一个入口下方那句说明：窗口与页面相同（进缓存键） */
export function sloDomainInsightQuery(clusterId: string, host: string, window: string) {
  return queryOptions({
    queryKey: insightKeys.scope("slo.domain", clusterId, `${host}@${window}`),
    queryFn: async ({ signal }) => (await getInsight("slo.domain", clusterId, host, signal, window)).data,
    refetchInterval: REFRESH.slow,
    staleTime: REFRESH.slow,
    enabled: clusterId !== "" && host !== "",
  });
}

/** 事件页那句结论：与事件页的汇总同一个时区（进缓存键） */
export function incidentsInsightQuery(clusterId: string, tz: string) {
  return queryOptions({
    queryKey: insightKeys.scope("incidents", clusterId, `@${tz}`),
    queryFn: async ({ signal }) => (await getIncidentsInsight(clusterId, tz, signal)).data,
    refetchInterval: REFRESH.slow,
    staleTime: REFRESH.slow,
    enabled: clusterId !== "",
  });
}

/** 总览简报：和结论同一刷新档；tz 是看的人的设备时区（进缓存键） */
export function overviewBriefQuery(clusterId: string, tz: string) {
  return queryOptions({
    queryKey: [...insightKeys.brief(clusterId), tz] as const,
    queryFn: ({ signal }) => getOverviewBrief(clusterId, tz, signal),
    refetchInterval: REFRESH.slow,
    staleTime: REFRESH.slow,
    enabled: clusterId !== "",
  });
}
