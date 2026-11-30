/**
 * 基础设施页的取数：顶上四个数与按命名空间、节点表、资源个数。直接调 api/ 并解包。
 * 都是 0 级数据（metrics.read / cluster.read），访客也看真实数据。
 */
import { queryOptions } from "@tanstack/react-query";
import { getMetricsNodes, getMetricsSummary } from "@/api/observe-metrics";
import { getResourceCounts } from "@/api/resources";
import { infraKeys } from "./keys";
import { REFRESH } from "./refresh";

export function infraSummaryQuery(clusterId: string) {
  return queryOptions({
    queryKey: infraKeys.summary(clusterId),
    queryFn: async ({ signal }) => (await getMetricsSummary(clusterId, signal)).data.data,
    refetchInterval: REFRESH.fast,
    staleTime: REFRESH.fast,
    enabled: clusterId !== "",
  });
}

export function infraNodesQuery(clusterId: string) {
  return queryOptions({
    queryKey: infraKeys.nodes(clusterId),
    queryFn: async ({ signal }) => (await getMetricsNodes(clusterId, signal)).data.data ?? [],
    refetchInterval: REFRESH.fast,
    staleTime: REFRESH.fast,
    enabled: clusterId !== "",
  });
}

export function resourceCountsQuery(clusterId: string) {
  return queryOptions({
    queryKey: infraKeys.counts(clusterId),
    queryFn: async ({ signal }) => (await getResourceCounts(clusterId, signal)).data,
    refetchInterval: REFRESH.standard,
    staleTime: REFRESH.standard,
    enabled: clusterId !== "",
  });
}
