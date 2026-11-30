/**
 * 指标页的取数描述（直接调 api/ 并解包）
 *
 * - 快照（汇总 + 各节点当前读数）与硬件健康矩阵：两个独立的查询并行取，硬件失败不拖垮快照
 * - 节点历史：每个「节点 + 时间范围」一个查询，各自缓存。
 *   集群趋势图（top 节点）与节点展开面板用同一个工厂，同一个节点只请求一份
 */
import { queryOptions } from "@tanstack/react-query";
import { getMetricsHardware, getMetricsNodes, getMetricsSummary } from "@/api/observe-metrics";
import { getNodeMetricsHistory } from "@/api/node-metrics";
import type { ClusterNodeMetricsSnapshot } from "@/types/node-metrics";
import { metricsKeys } from "./keys";
import { REFRESH } from "./refresh";

/** 集群节点指标快照（实时）：summary 与 nodes 来自同一份快照，并行取 */
export function metricsSnapshotQuery(clusterId: string) {
  return queryOptions({
    queryKey: metricsKeys.snapshot(clusterId),
    queryFn: async ({ signal }): Promise<ClusterNodeMetricsSnapshot> => {
      const [summary, nodes] = await Promise.all([getMetricsSummary(clusterId, signal), getMetricsNodes(clusterId, signal)]);
      return { summary: summary.data.data, nodes: nodes.data.data ?? [] };
    },
    refetchInterval: REFRESH.fast,
    staleTime: REFRESH.fast,
    enabled: clusterId !== "",
  });
}

/** 硬件健康矩阵（实时；阈值判定在后端完成） */
export function hardwareHealthQuery(clusterId: string) {
  return queryOptions({
    queryKey: metricsKeys.hardware(clusterId),
    queryFn: async ({ signal }) => (await getMetricsHardware(clusterId, signal)).data.data,
    refetchInterval: REFRESH.fast,
    staleTime: REFRESH.fast,
    enabled: clusterId !== "",
  });
}

/**
 * 单个节点最近 hours 小时的历史时序。
 *
 * 不跟着快照的 10 秒轮询走：趋势点是分钟级的，一分钟刷新一次就看得到新点。
 * 快照每刷新一轮，top 节点的名单可能变，但名单里没变的节点键不变，不会重新请求。
 */
export function nodeMetricsHistoryQuery(clusterId: string, nodeName: string, hours: number) {
  return queryOptions({
    queryKey: metricsKeys.nodeHistory(clusterId, nodeName, hours),
    queryFn: async ({ signal }) => (await getNodeMetricsHistory(clusterId, nodeName, hours, signal)).data,
    refetchInterval: REFRESH.minute,
    staleTime: REFRESH.minute,
    enabled: clusterId !== "" && nodeName !== "",
  });
}
