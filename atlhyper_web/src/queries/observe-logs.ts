/**
 * 日志页的取数描述
 *
 * 列表与直方图是两个独立的查询：直方图只有计数（所有人可见），列表是日志正文（需要 logs.read）。
 * 两者互不依赖 —— 列表的键里只有它自己的查询条件，直方图返回什么都不会让列表重新请求。
 */
import { infiniteQueryOptions, keepPreviousData, queryOptions } from "@tanstack/react-query";
import { getLogsSummary, queryLogHistogram, queryLogs } from "./logs-fetch";
import type { LogHistogramParams, LogQueryParams } from "@/types/observe-query";
import type { LogQueryResult } from "@/types/model/log";
import { logsKeys } from "./keys";
import { REFRESH } from "./refresh";

/** 直方图上 brush 选中的一段：从第一个桶的起点到最后一个桶的起点，外加选中那一刻的桶宽 */
export interface BrushedBuckets {
  firstBucketStartMs: number;
  lastBucketStartMs: number;
  /** 选中那一刻的桶宽。和选区存在一起，列表请求就不必再去读直方图的返回 */
  bucketIntervalMs: number;
}

/**
 * 日志页的列表：按后端给的 nextOffset 往前翻（翻页由后端做，到 maxRows 为止）。
 * live = 实时：只取第一页、按 REFRESH.moderate 刷新；暂停时（params 里是固定的 startTime / endTime）不刷新，往前翻的页都在同一段时间里
 */
export function logPagesQuery(clusterId: string, params: Omit<LogQueryParams, "offset">, live: boolean, canReadLogs: boolean) {
  return infiniteQueryOptions({
    queryKey: logsKeys.pages(clusterId, params),
    queryFn: ({ signal, pageParam }) => queryLogs(clusterId, { ...params, offset: pageParam }, signal),
    initialPageParam: 0,
    getNextPageParam: (last: LogQueryResult) => last.nextOffset ?? undefined,
    refetchInterval: live ? REFRESH.moderate : false,
    staleTime: live ? REFRESH.moderate : Infinity,
    placeholderData: keepPreviousData,
    enabled: clusterId !== "" && canReadLogs,
  });
}

/** 日志直方图（按级别分桶的计数）。只有计数，不需要权限 */
export function logHistogramQuery(clusterId: string, params: LogHistogramParams) {
  return queryOptions({
    queryKey: logsKeys.histogram(clusterId, params),
    queryFn: ({ signal }) => queryLogHistogram(clusterId, params, signal),
    refetchInterval: REFRESH.moderate,
    staleTime: REFRESH.moderate,
    // 换筛选条件时先留着上一份图，不闪成「暂无数据」
    placeholderData: keepPreviousData,
    enabled: clusterId !== "",
  });
}

/**
 * 某条链路关联的全部日志（链路详情的「日志」标签页）。
 *
 * 链路是历史数据，日志只在打开时取一次，不轮询。
 */
export function traceLogsQuery(clusterId: string, traceId: string, limit: number, canReadLogs: boolean) {
  return queryOptions({
    queryKey: logsKeys.traceLogs(clusterId, traceId, limit),
    queryFn: async ({ signal }) => (await queryLogs(clusterId, { traceId, limit }, signal)).logs,
    enabled: clusterId !== "" && traceId !== "" && canReadLogs,
  });
}

/** 日志摘要（快照里最近 5 分钟的计数：级别、服务、命名空间）。只有计数，不需要权限 */
export function logsSummaryQuery(clusterId: string) {
  return queryOptions({
    queryKey: logsKeys.summary(clusterId),
    queryFn: ({ signal }) => getLogsSummary(clusterId, signal),
    refetchInterval: REFRESH.moderate,
    staleTime: REFRESH.moderate,
    enabled: clusterId !== "",
  });
}
