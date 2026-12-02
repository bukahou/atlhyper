/**
 * 资源抽屉的详情查询：键与旧的详情同前缀（cluster/{kind}-detail），写操作之后随 resourceScope 一起失效
 */
import { queryOptions } from "@tanstack/react-query";
import { getResourceDetail, hasDetail as hasDetailApi, type DetailKind } from "@/api/resource-detail";
import { clusterKeys } from "./keys";
import { REFRESH } from "./refresh";

export function resourceDetailQuery<K extends DetailKind>(clusterId: string, kind: K, target: { namespace: string; name: string }) {
  return queryOptions({
    queryKey: clusterKeys.resourceDetail(kind, clusterId, target),
    queryFn: ({ signal }) => getResourceDetail(kind, { cluster_id: clusterId, namespace: target.namespace, name: target.name }, signal),
    refetchInterval: REFRESH.standard,
    staleTime: REFRESH.standard,
    enabled: clusterId !== "" && target.name !== "",
    retry: false,
  });
}

/** 这一类有没有自己的详情接口（抽屉据此决定显示各类自己的块，还是清单那一行） */
export const hasDetail = (kind: string): kind is DetailKind => hasDetailApi(kind);
