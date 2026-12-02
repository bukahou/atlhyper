/**
 * Pod 的资源曲线的取数。kubelet 统计 30 秒采一次，按「慢」的一档刷新。
 */
import { queryOptions } from "@tanstack/react-query";
import { getWorkloadSeries, type PodSeriesMetric, type WorkloadKind } from "@/api/pod-series";
import { REFRESH } from "./refresh";
import { podSeriesKeys } from "./keys";

/** 一个工作负载所有 Pod 最近 1 小时的曲线 */
export function workloadSeriesQuery(clusterId: string, namespace: string, kind: WorkloadKind, name: string, metric: PodSeriesMetric) {
  return queryOptions({
    queryKey: podSeriesKeys.workload(clusterId, namespace, kind, name, metric),
    queryFn: ({ signal }) => getWorkloadSeries(clusterId, namespace, kind, name, metric, {}, signal),
    refetchInterval: REFRESH.slow,
    staleTime: REFRESH.slow,
    enabled: clusterId !== "" && namespace !== "" && name !== "",
  });
}
