/**
 * 资源抽屉：单个对象的详情（GET /api/v2/{kinds}/detail，每类一个接口）。类型由规格生成
 */
import type { components } from "@/types/api.gen";
import type { ListCollection } from "./list-collection";
import { get } from "./request";

type S = components["schemas"];
export type DeploymentDetail = S["DeploymentDetail"];
export type StatefulSetDetail = S["StatefulSetDetail"];
export type DaemonSetDetail = S["DaemonSetDetail"];
export type JobDetail = S["JobDetail"];
export type CronJobDetail = S["CronJobDetail"];
export type PodDetail = S["PodDetail"];
export type DetailContainer = S["DetailContainer"];
export type DetailPod = S["DetailPod"];
export type DetailResources = S["DetailResources"];
export type DetailProbe = S["DetailProbe"];
export type DetailRef = S["DetailRef"];
export type K8sServiceDetail = S["K8sServiceDetail"];
export type IngressDetail = S["IngressDetail"];
export type NetworkPolicyDetail = S["NetworkPolicyDetail"];
export type DetailPolicyRule = S["DetailPolicyRule"];
export type PVDetail = S["PVDetail"];
export type PVCDetail = S["PVCDetail"];
export type ConfigMapDetail = S["ConfigMapDetail"];
export type SecretDetail = S["SecretDetail"];
export type ServiceAccountDetail = S["ServiceAccountDetail"];
export type ResourceQuotaDetail = S["ResourceQuotaDetail"];
export type LimitRangeDetail = S["LimitRangeDetail"];
export type NamespaceDetail = S["NamespaceDetail"];

/** 有详情接口的类型 → 它的详情类型与路径 */
export interface ResourceDetails {
  deployment: DeploymentDetail;
  statefulset: StatefulSetDetail;
  daemonset: DaemonSetDetail;
  job: JobDetail;
  cronjob: CronJobDetail;
  pod: PodDetail;
  service: K8sServiceDetail;
  ingress: IngressDetail;
  networkpolicy: NetworkPolicyDetail;
  persistentvolume: PVDetail;
  persistentvolumeclaim: PVCDetail;
  configmap: ConfigMapDetail;
  secret: SecretDetail;
  serviceaccount: ServiceAccountDetail;
  resourcequota: ResourceQuotaDetail;
  limitrange: LimitRangeDetail;
  namespace: NamespaceDetail;
}
export type DetailKind = keyof ResourceDetails;

const PATH: Record<DetailKind, string> = {
  deployment: "/api/v2/deployments/detail",
  statefulset: "/api/v2/statefulsets/detail",
  daemonset: "/api/v2/daemonsets/detail",
  job: "/api/v2/jobs/detail",
  cronjob: "/api/v2/cronjobs/detail",
  pod: "/api/v2/pods/detail",
  service: "/api/v2/services/detail",
  ingress: "/api/v2/ingresses/detail",
  networkpolicy: "/api/v2/network-policies/detail",
  persistentvolume: "/api/v2/pvs/detail",
  persistentvolumeclaim: "/api/v2/pvcs/detail",
  configmap: "/api/v2/configmaps/detail",
  secret: "/api/v2/secrets/detail",
  serviceaccount: "/api/v2/service-accounts/detail",
  resourcequota: "/api/v2/resource-quotas/detail",
  limitrange: "/api/v2/limit-ranges/detail",
  namespace: "/api/v2/namespaces/detail",
};

export const hasDetail = (kind: string): kind is DetailKind => kind in PATH;

/** 详情与这一类这一轮的采集情况（沿用上次时详情是 collection.lastSuccessAt 那一次采到的） */
export interface Detailed<T> {
  item: T;
  collection: ListCollection;
}

export async function getResourceDetail<K extends DetailKind>(kind: K, params: { cluster_id: string; namespace: string; name: string }, signal?: AbortSignal): Promise<Detailed<ResourceDetails[K]>> {
  const res = await get<{ message: string; data: ResourceDetails[K]; collection: ListCollection }>(PATH[kind], params, signal);
  return { item: res.data.data, collection: res.data.collection };
}

/** 详情 404 not_collected（规格 DetailNotCollected）：找不到对象、而这一类这一轮没采到，取出这一类的采集情况；别的错误返回 null */
export function notCollectedOf(error: unknown): ListCollection | null {
  const data = (error as { response?: { data?: Partial<S["DetailNotCollected"]> } } | null)?.response?.data;
  return data?.code === "not_collected" && data.collection ? data.collection : null;
}
