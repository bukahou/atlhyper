/**
 * 资源抽屉的详情查询：键与旧的详情同前缀（cluster/{kind}-detail），写操作之后随 resourceScope 一起失效
 */
import { queryOptions } from "@tanstack/react-query";
import { getResourceDetail, hasDetail as hasDetailApi, type DetailKind } from "@/api/resource-detail";
import { clusterKeys, type ClusterResourceKind } from "./keys";

/** 缓存键沿用各类旧的简写（写操作后按 resourceScope 失效的范围不变） */
const KEY_KIND: Record<DetailKind, ClusterResourceKind> = {
  deployment: "deployment",
  statefulset: "statefulset",
  daemonset: "daemonset",
  job: "job",
  cronjob: "cronjob",
  pod: "pod",
  service: "service",
  ingress: "ingress",
  networkpolicy: "netpol",
  persistentvolume: "pv",
  persistentvolumeclaim: "pvc",
  configmap: "namespace",
  secret: "namespace",
  serviceaccount: "sa",
  resourcequota: "quota",
  limitrange: "limit",
  namespace: "namespace",
};
import { REFRESH } from "./refresh";

export function resourceDetailQuery<K extends DetailKind>(clusterId: string, kind: K, target: { namespace: string; name: string }) {
  return queryOptions({
    queryKey: [...clusterKeys.resourceDetail(KEY_KIND[kind], clusterId, target), kind] as const,
    queryFn: ({ signal }) => getResourceDetail(kind, { cluster_id: clusterId, namespace: target.namespace, name: target.name }, signal),
    refetchInterval: REFRESH.standard,
    staleTime: REFRESH.standard,
    enabled: clusterId !== "" && target.name !== "",
    retry: false,
  });
}

/** 这一类有没有自己的详情接口（抽屉据此决定显示各类自己的块，还是清单那一行） */
export const hasDetail = (kind: string): kind is DetailKind => hasDetailApi(kind);
