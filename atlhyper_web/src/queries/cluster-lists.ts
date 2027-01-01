/**
 * 资源清单的取数描述：K8s 各类资源的列表。
 *
 * 按默认档轮询、没有集群时不启用。类别与地址登记在 api/resource-lists.ts 的一张表里；
 * 命名空间、ConfigMap、Secret 的回应或启用条件不同，各有自己的工厂。
 */
import { queryOptions } from "@tanstack/react-query";
import { listed } from "@/api/list-collection";
import { getResourceList, type ListedResourceKind } from "@/api/resource-lists";
import { getConfigMapList, getNamespaceList, getSecretList } from "./cluster-fetch";
import { clusterKeys } from "./keys";
import { REFRESH } from "./refresh";

/** 某一类资源的列表与它这一轮的采集情况 */
export function resourceListQuery<K extends ListedResourceKind>(kind: K, clusterId: string) {
  return queryOptions({
    queryKey: clusterKeys.resourceList(kind, clusterId),
    queryFn: async ({ signal }) => listed((await getResourceList(kind, clusterId, signal)).data),
    refetchInterval: REFRESH.standard,
    staleTime: REFRESH.standard,
    enabled: clusterId !== "",
  });
}

export function namespaceListQuery(clusterId: string) {
  return queryOptions({
    queryKey: clusterKeys.resourceList("namespace", clusterId),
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
