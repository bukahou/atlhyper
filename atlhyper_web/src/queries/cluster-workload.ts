/**
 * 集群资源的取数描述 —— 工作负载（StatefulSet / DaemonSet / Job / CronJob）
 *
 * 约定同 cluster.ts：列表按默认档轮询、没有集群时不启用；
 * 详情的键带 namespace 与 name、目标不完整时不启用、不轮询。
 */
import { queryOptions } from "@tanstack/react-query";
import { getCronJobList, getDaemonSetList, getJobList, getStatefulSetList } from "./cluster-fetch";
import { clusterKeys } from "./keys";
import { REFRESH } from "./refresh";

// ============================================================
// StatefulSet
// ============================================================

export function statefulSetListQuery(clusterId: string) {
  return queryOptions({
    queryKey: clusterKeys.resourceList("statefulset", clusterId),
    queryFn: ({ signal }) => getStatefulSetList({ cluster_id: clusterId }, signal),
    refetchInterval: REFRESH.standard,
    staleTime: REFRESH.standard,
    enabled: clusterId !== "",
  });
}

// ============================================================
// DaemonSet
// ============================================================

export function daemonSetListQuery(clusterId: string) {
  return queryOptions({
    queryKey: clusterKeys.resourceList("daemonset", clusterId),
    queryFn: ({ signal }) => getDaemonSetList({ cluster_id: clusterId }, signal),
    refetchInterval: REFRESH.standard,
    staleTime: REFRESH.standard,
    enabled: clusterId !== "",
  });
}

// ============================================================
// Job
// ============================================================

export function jobListQuery(clusterId: string) {
  return queryOptions({
    queryKey: clusterKeys.resourceList("job", clusterId),
    queryFn: ({ signal }) => getJobList({ cluster_id: clusterId }, signal),
    refetchInterval: REFRESH.standard,
    staleTime: REFRESH.standard,
    enabled: clusterId !== "",
  });
}

// ============================================================
// CronJob
// ============================================================

export function cronJobListQuery(clusterId: string) {
  return queryOptions({
    queryKey: clusterKeys.resourceList("cronjob", clusterId),
    queryFn: ({ signal }) => getCronJobList({ cluster_id: clusterId }, signal),
    refetchInterval: REFRESH.standard,
    staleTime: REFRESH.standard,
    enabled: clusterId !== "",
  });
}
