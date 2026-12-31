/**
 * 指标页的取数描述（直接调 api/ 并解包）
 *
 * - 节点历史：每个「节点 + 时间范围」一个查询，各自缓存。
 *   集群趋势图（top 节点）与节点展开面板用同一个工厂，同一个节点只请求一份
 */
import { queryOptions } from "@tanstack/react-query";
import { getNodeMetricsHistory, type ChartSpan } from "@/api/node-metrics";
import { metricsKeys } from "./keys";
import { REFRESH } from "./refresh";

/**
 * 单个节点最近 hours 小时的历史时序。
 *
 * 不跟着快照的 10 秒轮询走：趋势点是分钟级的，一分钟刷新一次就看得到新点。
 * 快照每刷新一轮，top 节点的名单可能变，但名单里没变的节点键不变，不会重新请求。
 */
export function nodeMetricsHistoryQuery(clusterId: string, nodeName: string, span: ChartSpan) {
  return queryOptions({
    queryKey: metricsKeys.nodeHistory(clusterId, nodeName, span),
    queryFn: async ({ signal }) => {
      const r = await getNodeMetricsHistory(clusterId, nodeName, span, signal);
      return { series: r.data, nicDrops: r.nicDrops };
    },
    refetchInterval: REFRESH.minute,
    staleTime: REFRESH.minute,
    enabled: clusterId !== "" && nodeName !== "",
  });
}
