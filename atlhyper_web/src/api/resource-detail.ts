/**
 * 资源抽屉：单个对象的详情（GET /api/v2/{kinds}/detail，每类一个接口）。类型由规格生成
 */
import type { components } from "@/types/api.gen";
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

/** 有详情接口的类型 → 它的详情类型与路径 */
export interface ResourceDetails {
  deployment: DeploymentDetail;
  statefulset: StatefulSetDetail;
  daemonset: DaemonSetDetail;
  job: JobDetail;
  cronjob: CronJobDetail;
  pod: PodDetail;
}
export type DetailKind = keyof ResourceDetails;

const PATH: Record<DetailKind, string> = {
  deployment: "/api/v2/deployments/detail",
  statefulset: "/api/v2/statefulsets/detail",
  daemonset: "/api/v2/daemonsets/detail",
  job: "/api/v2/jobs/detail",
  cronjob: "/api/v2/cronjobs/detail",
  pod: "/api/v2/pods/detail",
};

export const hasDetail = (kind: string): kind is DetailKind => kind in PATH;

export async function getResourceDetail<K extends DetailKind>(kind: K, params: { cluster_id: string; namespace: string; name: string }, signal?: AbortSignal): Promise<ResourceDetails[K]> {
  const res = await get<{ message: string; data: ResourceDetails[K] }>(PATH[kind], params, signal);
  return res.data.data;
}
