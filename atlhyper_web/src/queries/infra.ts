/**
 * 基础设施页的取数：顶上四个数与按命名空间、节点与机器的表、资源个数。直接调 api/ 并解包。
 * 都是 0 级数据（metrics.read / cluster.read），访客也看真实数据。
 */
import { queryOptions } from "@tanstack/react-query";
import { getMachineRows, getMetricsSummary, getNodeDetail } from "@/api/observe-metrics";
import { getNodePods, type NodePodSort } from "@/api/pod";
import { getResourceCounts } from "@/api/resources";
import { infraKeys } from "./keys";
import { REFRESH } from "./refresh";
import { withFields } from "@/lib/unreadable";

export function infraSummaryQuery(clusterId: string) {
  return queryOptions({
    queryKey: infraKeys.summary(clusterId),
    queryFn: async ({ signal }) => (await getMetricsSummary(clusterId, signal)).data.data,
    refetchInterval: REFRESH.fast,
    staleTime: REFRESH.fast,
    enabled: clusterId !== "",
  });
}

/** 节点页那张表：K8s 节点与不在 K8s 里的机器一起 */
export function machineRowsQuery(clusterId: string) {
  return queryOptions({
    queryKey: infraKeys.machines(clusterId),
    queryFn: async ({ signal }) => withFields((await getMachineRows(clusterId, signal)).data, "rows"),
    refetchInterval: REFRESH.fast,
    staleTime: REFRESH.fast,
    enabled: clusterId !== "",
  });
}

export function resourceCountsQuery(clusterId: string) {
  return queryOptions({
    queryKey: infraKeys.counts(clusterId),
    queryFn: async ({ signal }) => withFields((await getResourceCounts(clusterId, signal)).data, "sections", "groups"),
    refetchInterval: REFRESH.standard,
    staleTime: REFRESH.standard,
    enabled: clusterId !== "",
  });
}

/** 单个节点：节点表那一行 + 硬件与系统 */
export function nodeDetailQuery(clusterId: string, nodeName: string) {
  return queryOptions({
    queryKey: infraKeys.node(clusterId, nodeName),
    queryFn: async ({ signal }) => (await getNodeDetail(clusterId, nodeName, signal)).data.data,
    refetchInterval: REFRESH.fast,
    staleTime: REFRESH.fast,
    enabled: clusterId !== "" && nodeName !== "",
  });
}

/** 节点上的 Pod：没结束的与已结束的分两组，按 sort 从高到低（后端排） */
export function nodePodsQuery(clusterId: string, nodeName: string, sort: NodePodSort) {
  return queryOptions({
    queryKey: infraKeys.nodePods(clusterId, nodeName, sort),
    // 与 Pod 列表同一个采集情况一起给（这个节点上的 Pod 是快照里 Pod 那一类的一部分）
    queryFn: async ({ signal }) => {
      const r = (await getNodePods({ cluster_id: clusterId, node: nodeName, sort }, signal)).data;
      return { ...r.data, collection: r.collection };
    },
    refetchInterval: REFRESH.fast,
    staleTime: REFRESH.fast,
    enabled: clusterId !== "" && nodeName !== "",
  });
}
