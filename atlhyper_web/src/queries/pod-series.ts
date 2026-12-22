/**
 * Pod 的资源曲线的取数。kubelet 统计 30 秒采一次，按「慢」的一档刷新。
 */
import { queryOptions } from "@tanstack/react-query";
import { getPodSeries, getWorkloadSeries, type PodSeriesMetric, type WorkloadKind } from "@/api/pod-series";
import { REFRESH } from "./refresh";
import type { WindowRange } from "./window-range";
import { podSeriesKeys } from "./keys";
import { withFields } from "@/lib/unreadable";

/** 一个 Pod 在顶栏时间范围里的曲线（格宽由后端按范围定） */
export function podSeriesQuery(clusterId: string, namespace: string, name: string, metric: PodSeriesMetric, range: WindowRange) {
  return queryOptions({
    queryKey: podSeriesKeys.pod(clusterId, namespace, name, metric, range.key),
    queryFn: async ({ signal }) => withFields(await getPodSeries(clusterId, namespace, name, metric, range.resolve(), signal), "points"),
    refetchInterval: REFRESH.slow,
    staleTime: REFRESH.slow,
    enabled: clusterId !== "" && namespace !== "" && name !== "",
  });
}

/** 一个工作负载所有 Pod 在顶栏时间范围里的曲线（格宽由后端按范围定） */
export function workloadSeriesQuery(clusterId: string, namespace: string, kind: WorkloadKind, name: string, metric: PodSeriesMetric, range: WindowRange) {
  return queryOptions({
    queryKey: podSeriesKeys.workload(clusterId, namespace, kind, name, metric, range.key),
    queryFn: async ({ signal }) => withFields(await getWorkloadSeries(clusterId, namespace, kind, name, metric, range.resolve(), signal), "points"),
    refetchInterval: REFRESH.slow,
    staleTime: REFRESH.slow,
    enabled: clusterId !== "" && namespace !== "" && name !== "",
  });
}
