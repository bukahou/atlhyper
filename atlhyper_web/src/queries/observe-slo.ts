/**
 * SLO 页的取数描述
 *
 * window 是 SLO 的预聚合窗口（1h / 6h / 24h / 3d / 7d），由页面把全局时间范围贴合后传进来
 * （见 hooks/useObserveTimeRange 的 sloWindows）。集群由调用方用 useCurrentCluster 得到。
 */
import type { TimeRangeParams } from "@/lib/time-range";
import { mutationOptions, queryOptions } from "@tanstack/react-query";
import {
  getSLODomainErrors,
  getSLODomainHistory,
  getSLODomains,
  getSLOLatencyDistribution,
  upsertSLOTarget,
} from "./slo-fetch";
import { sloKeys } from "./keys";
import { insightKeys } from "./keys-ui";
import { REFRESH } from "./refresh";
import { withFields } from "@/lib/unreadable";

/** 域名 SLO 清单 + 汇总 */
export function sloDomainsQuery(clusterId: string, window: string) {
  return queryOptions({
    queryKey: sloKeys.domains(clusterId, window),
    queryFn: async ({ signal }) => withFields(await getSLODomains({ clusterId, timeRange: window }, signal), "domains", "summary"),
    refetchInterval: REFRESH.slow,
    staleTime: REFRESH.slow,
    enabled: clusterId !== "",
  });
}

/** SLO 页：按顶栏的时间范围取，后端换成预先算好的一档（响应里 window、windowNote 说用了哪档、怎么换的） */
/** envGroup：看哪一组环境（空串 = 全部；null = 还不知道，先不取） */
export function sloDomainsForRangeQuery(clusterId: string, range: TimeRangeParams, envGroup: string | null) {
  return queryOptions({
    queryKey: [...sloKeys.domainsForRange(clusterId, range), { envGroup }] as const,
    queryFn: ({ signal }) =>
      getSLODomains({ clusterId, ...(range.since ? { since: range.since } : { from: range.startTime, to: range.endTime }), envGroup: envGroup ?? "" }, signal),
    refetchInterval: REFRESH.slow,
    staleTime: REFRESH.slow,
    enabled: clusterId !== "" && envGroup !== null,
  });
}

/** 某个域名的 SLO 历史点（展开行的「预算」标签页用；只在标签页打开时取） */
export function sloDomainHistoryQuery(clusterId: string, host: string, window: string) {
  return queryOptions({
    queryKey: sloKeys.domainHistory(clusterId, host, window),
    queryFn: async ({ signal }) => withFields(await getSLODomainHistory({ clusterId, host, timeRange: window }, signal), "history"),
    enabled: clusterId !== "" && host !== "",
  });
}

/** 某个域名的延迟分布（展开行的「延迟」标签页用；只在标签页打开时取） */
export function sloLatencyDistributionQuery(clusterId: string, domain: string, window: string) {
  return queryOptions({
    queryKey: sloKeys.latency(clusterId, domain, window),
    queryFn: ({ signal }) => getSLOLatencyDistribution({ clusterId, domain, timeRange: window }, signal),
    enabled: clusterId !== "" && domain !== "",
  });
}

/** 某个域名在查看窗口里的 5xx 按时间的分布（入口详情；取快照，与页面一起按 slow 刷新） */
export function sloDomainErrorsQuery(clusterId: string, host: string, window: string) {
  return queryOptions({
    queryKey: sloKeys.errors(clusterId, host, window),
    queryFn: async ({ signal }) => withFields(await getSLODomainErrors({ clusterId, host, timeRange: window }, signal), "buckets"),
    refetchInterval: REFRESH.slow,
    staleTime: REFRESH.slow,
    enabled: clusterId !== "" && host !== "",
  });
}

/** 一个域名的 SLO 目标（滚动窗口 + 可用率 + P95） */
export interface SLOTargetChange {
  host: string;
  windowDays: number;
  availabilityTarget: number;
  p95LatencyTarget: number;
}

/**
 * 保存域名的 SLO 目标。
 *
 * 目标变了，错误预算、燃烧率、状态都跟着变，所以成功后让全部 SLO 查询重新取数。
 * 不等它们取完：目标已经存好，保存按钮不必为了刷新继续转圈。
 */
export function upsertSLOTargetMutation(clusterId: string) {
  return mutationOptions({
    mutationFn: (target: SLOTargetChange) => upsertSLOTarget({ clusterId, ...target }),
    onSuccess: (_saved, _target, _onMutateResult, context) => {
      void context.client.invalidateQueries({ queryKey: sloKeys.all });
      // 结论句按目标判（「在目标内」「目标 300 毫秒」），目标改了要一起重取
      void context.client.invalidateQueries({ queryKey: [...insightKeys.all, "slo"] });
      void context.client.invalidateQueries({ queryKey: [...insightKeys.all, "slo.domain"] });
    },
  });
}
