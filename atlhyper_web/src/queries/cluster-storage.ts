/**
 * 集群资源的取数描述 —— 存储（PV / PVC）
 *
 * 约定同 cluster.ts：列表按默认档轮询、没有集群时不启用；
 * 详情的键带 namespace 与 name、目标不完整时不启用、不轮询。
 */
import { queryOptions } from "@tanstack/react-query";
import { getPVCList, getPVList } from "./cluster-fetch";
import { clusterKeys } from "./keys";
import { REFRESH } from "./refresh";

// ============================================================
// PersistentVolume
// ============================================================

export function pvListQuery(clusterId: string) {
  return queryOptions({
    queryKey: clusterKeys.resourceList("pv", clusterId),
    queryFn: ({ signal }) => getPVList({ cluster_id: clusterId }, signal),
    refetchInterval: REFRESH.standard,
    staleTime: REFRESH.standard,
    enabled: clusterId !== "",
  });
}

// ============================================================
// PersistentVolumeClaim
// ============================================================

export function pvcListQuery(clusterId: string) {
  return queryOptions({
    queryKey: clusterKeys.resourceList("pvc", clusterId),
    queryFn: ({ signal }) => getPVCList({ cluster_id: clusterId }, signal),
    refetchInterval: REFRESH.standard,
    staleTime: REFRESH.standard,
    enabled: clusterId !== "",
  });
}
