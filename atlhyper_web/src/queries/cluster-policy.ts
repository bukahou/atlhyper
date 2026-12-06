/**
 * 集群资源的取数描述 —— 策略（NetworkPolicy / ResourceQuota / LimitRange / ServiceAccount）
 *
 * 约定同 cluster.ts：列表按默认档轮询、没有集群时不启用；
 * 详情的键带 namespace 与 name、目标不完整时不启用、不轮询。
 */
import { queryOptions } from "@tanstack/react-query";
import { getLimitRangeList, getNetworkPolicyList, getResourceQuotaList, getServiceAccountList } from "./cluster-fetch";
import { getHPAList, getGatewayList, getHTTPRouteList } from "@/api/scaling-routing";
import { clusterKeys } from "./keys";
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

// ============================================================
// HPA / HTTPRoute（只有列表，抽屉用列表这一行的各列）
// ============================================================

export function hpaListQuery(clusterId: string) {
  return queryOptions({
    queryKey: clusterKeys.resourceList("hpa", clusterId),
    queryFn: async ({ signal }) => (await getHPAList({ cluster_id: clusterId }, signal)).data.data ?? [],
    refetchInterval: REFRESH.standard,
    staleTime: REFRESH.standard,
    enabled: clusterId !== "",
  });
}

export function httpRouteListQuery(clusterId: string) {
  return queryOptions({
    queryKey: clusterKeys.resourceList("httproute", clusterId),
    queryFn: async ({ signal }) => (await getHTTPRouteList({ cluster_id: clusterId }, signal)).data.data ?? [],
    refetchInterval: REFRESH.standard,
    staleTime: REFRESH.standard,
    enabled: clusterId !== "",
  });
}

/** Gateway：清单与「没采到」（Agent 没有读权限）一起给 */
export function gatewayListQuery(clusterId: string) {
  return queryOptions({
    queryKey: clusterKeys.resourceList("gateway", clusterId),
    queryFn: async ({ signal }) => {
      const r = (await getGatewayList({ cluster_id: clusterId }, signal)).data;
      return { items: r.data ?? [], notCollected: r.notCollected === true };
    },
    refetchInterval: REFRESH.standard,
    staleTime: REFRESH.standard,
    enabled: clusterId !== "",
  });
}
