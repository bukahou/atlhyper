/**
 * K8s 各类资源的列表：各类只有地址不同，登记在一张表里；一行的形状由地址从接口规格推出来。
 * 加一类：在 LIST_PATH 加一行，清单页用 queries/cluster-lists.ts 的 resourceListQuery(kind, clusterId) 取。
 *
 * 不在表里的：命名空间（另带个数的采集情况）、ConfigMap 与 Secret（只有键名，在 namespace.ts）。
 * Gateway：Agent 没有读它的权限时 collection 是没采到、原因 no_permission。
 */
import type { paths } from "@/types/api.gen";
import { get } from "./request";
import type { CollectedList } from "./list-collection";

const LIST_PATH = {
  deployment: "/api/v2/deployments",
  statefulset: "/api/v2/statefulsets",
  daemonset: "/api/v2/daemonsets",
  job: "/api/v2/jobs",
  cronjob: "/api/v2/cronjobs",
  hpa: "/api/v2/hpas",
  pod: "/api/v2/pods",
  service: "/api/v2/services",
  ingress: "/api/v2/ingresses",
  gateway: "/api/v2/gateways",
  httproute: "/api/v2/httproutes",
  netpol: "/api/v2/network-policies",
  pv: "/api/v2/pvs",
  pvc: "/api/v2/pvcs",
  sa: "/api/v2/service-accounts",
  quota: "/api/v2/resource-quotas",
  limit: "/api/v2/limit-ranges",
} as const satisfies Record<string, keyof paths>;

/** 能按同一种方式取列表的资源类别 */
export type ListedResourceKind = keyof typeof LIST_PATH;

/** 这一类列表的一行 */
type ResourceRow<K extends ListedResourceKind> =
  paths[(typeof LIST_PATH)[K]]["get"]["responses"][200]["content"]["application/json"]["data"][number];

/** 一个集群里这一类的全部对象（不分命名空间） */
export function getResourceList<K extends ListedResourceKind>(kind: K, clusterId: string, signal?: AbortSignal) {
  return get<CollectedList<ResourceRow<K>>>(LIST_PATH[kind], { cluster_id: clusterId }, signal);
}
