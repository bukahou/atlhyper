/**
 * 集群资源的取数描述 —— 策略（NetworkPolicy / ResourceQuota / LimitRange / ServiceAccount）
 *
 * 约定同 cluster.ts：列表按默认档轮询、没有集群时不启用；
 * 详情的键带 namespace 与 name、目标不完整时不启用、不轮询。
 */
import { queryOptions } from "@tanstack/react-query";
import {
  getLimitRangeDetail,
  getLimitRangeList,
  getNetworkPolicyDetail,
  getNetworkPolicyList,
  getResourceQuotaDetail,
  getResourceQuotaList,
  getServiceAccountDetail,
  getServiceAccountList,
} from "./cluster-fetch";
import { clusterKeys, type NamespacedTarget } from "./keys";
import { REFRESH } from "./refresh";

// ============================================================
// NetworkPolicy
// ============================================================

export function networkPolicyListQuery(clusterId: string) {
  return queryOptions({
    queryKey: clusterKeys.resourceList("netpol", clusterId),
    queryFn: ({ signal }) => getNetworkPolicyList({ cluster_id: clusterId }, signal),
    refetchInterval: REFRESH.standard,
    staleTime: REFRESH.standard,
    enabled: clusterId !== "",
  });
}

export function networkPolicyDetailQuery(clusterId: string, target: NamespacedTarget) {
  return queryOptions({
    queryKey: clusterKeys.resourceDetail("netpol", clusterId, target),
    queryFn: ({ signal }) =>
      getNetworkPolicyDetail({ ClusterID: clusterId, Namespace: target.namespace, Name: target.name }, signal),
    enabled: clusterId !== "" && target.namespace !== "" && target.name !== "",
  });
}

// ============================================================
// ResourceQuota
// ============================================================

export function resourceQuotaListQuery(clusterId: string) {
  return queryOptions({
    queryKey: clusterKeys.resourceList("quota", clusterId),
    queryFn: ({ signal }) => getResourceQuotaList({ cluster_id: clusterId }, signal),
    refetchInterval: REFRESH.standard,
    staleTime: REFRESH.standard,
    enabled: clusterId !== "",
  });
}

export function resourceQuotaDetailQuery(clusterId: string, target: NamespacedTarget) {
  return queryOptions({
    queryKey: clusterKeys.resourceDetail("quota", clusterId, target),
    queryFn: ({ signal }) =>
      getResourceQuotaDetail({ ClusterID: clusterId, Namespace: target.namespace, Name: target.name }, signal),
    enabled: clusterId !== "" && target.namespace !== "" && target.name !== "",
  });
}

// ============================================================
// LimitRange
// ============================================================

export function limitRangeListQuery(clusterId: string) {
  return queryOptions({
    queryKey: clusterKeys.resourceList("limit", clusterId),
    queryFn: ({ signal }) => getLimitRangeList({ cluster_id: clusterId }, signal),
    refetchInterval: REFRESH.standard,
    staleTime: REFRESH.standard,
    enabled: clusterId !== "",
  });
}

export function limitRangeDetailQuery(clusterId: string, target: NamespacedTarget) {
  return queryOptions({
    queryKey: clusterKeys.resourceDetail("limit", clusterId, target),
    queryFn: ({ signal }) =>
      getLimitRangeDetail({ ClusterID: clusterId, Namespace: target.namespace, Name: target.name }, signal),
    enabled: clusterId !== "" && target.namespace !== "" && target.name !== "",
  });
}

// ============================================================
// ServiceAccount
// ============================================================

export function serviceAccountListQuery(clusterId: string) {
  return queryOptions({
    queryKey: clusterKeys.resourceList("sa", clusterId),
    queryFn: ({ signal }) => getServiceAccountList({ cluster_id: clusterId }, signal),
    refetchInterval: REFRESH.standard,
    staleTime: REFRESH.standard,
    enabled: clusterId !== "",
  });
}

export function serviceAccountDetailQuery(clusterId: string, target: NamespacedTarget) {
  return queryOptions({
    queryKey: clusterKeys.resourceDetail("sa", clusterId, target),
    queryFn: ({ signal }) =>
      getServiceAccountDetail({ ClusterID: clusterId, Namespace: target.namespace, Name: target.name }, signal),
    enabled: clusterId !== "" && target.namespace !== "" && target.name !== "",
  });
}
