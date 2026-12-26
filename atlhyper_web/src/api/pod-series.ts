/**
 * Pod 的资源曲线（kubelet 统计）：一个 Pod，或一个工作负载的所有 Pod（每格的平均与最高），带每个 Pod 的上限与申请量。类型由 api/openapi.yaml 生成。
 */
import type { components } from "@/types/api.gen";
import { get } from "./request";

export type PodSeriesView = components["schemas"]["PodSeriesView"];
export type PodSeriesPoint = components["schemas"]["PodSeriesPoint"];
export type PodThrottling = components["schemas"]["PodThrottling"];
export type PodSeriesMetric = components["schemas"]["PodSeriesMetric"];
export type WorkloadKind = "deployment" | "statefulset" | "daemonset";

/** 一个 Pod 的曲线；不在快照里的旧 Pod 也能查，只是没有上限。不给 window 时看最近 1 小时 */
export async function getPodSeries(
  clusterId: string,
  namespace: string,
  name: string,
  metric: PodSeriesMetric,
  window: { from?: string; to?: string } = {},
  signal?: AbortSignal,
): Promise<PodSeriesView> {
  const path = `/api/v2/observe/metrics/pods/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}/series`;
  return (await get<PodSeriesView>(path, { cluster_id: clusterId, metric, ...window }, signal)).data;
}

/** 不给 window 时看最近 1 小时 */
export async function getWorkloadSeries(
  clusterId: string,
  namespace: string,
  kind: WorkloadKind,
  name: string,
  metric: PodSeriesMetric,
  window: { from?: string; to?: string } = {},
  signal?: AbortSignal,
): Promise<PodSeriesView> {
  const path = `/api/v2/observe/metrics/workloads/${encodeURIComponent(namespace)}/${encodeURIComponent(kind)}/${encodeURIComponent(name)}/series`;
  return (await get<PodSeriesView>(path, { cluster_id: clusterId, metric, ...window }, signal)).data;
}
