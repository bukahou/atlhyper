/**
 * 新界面资源清单的平铺列表（Deployment / Service / Pod；其余各类的列表工厂在 cluster-workload / storage / policy）。
 * 约定同 cluster.ts：按默认档轮询、没有集群时不启用。
 */
import { queryOptions } from "@tanstack/react-query";
import { getConfigMapList, getDeploymentList, getIngressList, getNamespaceList, getPodList, getSecretList, getServiceList } from "./cluster-fetch";
import { clusterKeys } from "./keys";
import { REFRESH } from "./refresh";

export function deploymentListQuery(clusterId: string) {
  return queryOptions({
    queryKey: clusterKeys.resourceFlatList("deployment", clusterId),
    queryFn: ({ signal }) => getDeploymentList({ cluster_id: clusterId }, signal),
    refetchInterval: REFRESH.standard,
    staleTime: REFRESH.standard,
    enabled: clusterId !== "",
  });
}

export function serviceListQuery(clusterId: string) {
  return queryOptions({
    queryKey: clusterKeys.resourceFlatList("service", clusterId),
    queryFn: ({ signal }) => getServiceList({ cluster_id: clusterId }, signal),
    refetchInterval: REFRESH.standard,
    staleTime: REFRESH.standard,
    enabled: clusterId !== "",
  });
}

export function podListQuery(clusterId: string) {
  return queryOptions({
    queryKey: clusterKeys.resourceFlatList("pod", clusterId),
    queryFn: ({ signal }) => getPodList({ cluster_id: clusterId }, signal),
    refetchInterval: REFRESH.standard,
    staleTime: REFRESH.standard,
    enabled: clusterId !== "",
  });
}

export function ingressListQuery(clusterId: string) {
  return queryOptions({
    queryKey: clusterKeys.resourceFlatList("ingress", clusterId),
    queryFn: ({ signal }) => getIngressList({ cluster_id: clusterId }, signal),
    refetchInterval: REFRESH.standard,
    staleTime: REFRESH.standard,
    enabled: clusterId !== "",
  });
}

export function namespaceListQuery(clusterId: string) {
  return queryOptions({
    queryKey: clusterKeys.resourceFlatList("namespace", clusterId),
    queryFn: ({ signal }) => getNamespaceList({ cluster_id: clusterId }, signal),
    refetchInterval: REFRESH.standard,
    staleTime: REFRESH.standard,
    enabled: clusterId !== "",
  });
}

/** 全部命名空间的 ConfigMap（只有名字与键名） */
export function configMapAllQuery(clusterId: string) {
  return queryOptions({
    queryKey: clusterKeys.configMapList(clusterId, ""),
    queryFn: ({ signal }) => getConfigMapList({ cluster_id: clusterId, namespace: "" }, signal),
    refetchInterval: REFRESH.standard,
    staleTime: REFRESH.standard,
    enabled: clusterId !== "",
  });
}

/** 全部命名空间的 Secret（只有名字与键名）；没有 secret.read 不发请求 */
export function secretAllQuery(clusterId: string, canReadSecrets: boolean) {
  return queryOptions({
    queryKey: clusterKeys.secretList(clusterId, ""),
    queryFn: ({ signal }) => getSecretList({ cluster_id: clusterId, namespace: "" }, signal),
    refetchInterval: REFRESH.standard,
    staleTime: REFRESH.standard,
    enabled: clusterId !== "" && canReadSecrets,
  });
}
