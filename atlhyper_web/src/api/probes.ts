/**
 * 外部探测（S1）：SLO 页「从外面看」与探测配置。状态、状态条、证书、标签都由后端判。类型由 api/openapi.yaml 生成。
 */
import type { components } from "@/types/api.gen";
import { get, put } from "./request";

export type ProbeList = components["schemas"]["ProbeList"];
export type ProbeItem = components["schemas"]["ProbeItem"];
export type ProbeSeries = components["schemas"]["ProbeSeries"];
export type ProbeConfigList = components["schemas"]["ProbeConfigList"];
export type ProbeTargetView = components["schemas"]["ProbeTargetView"];
export type ProbeConfigInput = components["schemas"]["ProbeConfigInput"];

export async function listProbes(clusterId: string, signal?: AbortSignal): Promise<ProbeList> {
  return (await get<ProbeList>("/api/v2/probes", { cluster_id: clusterId }, signal)).data;
}

export async function listProbeConfig(clusterId: string, signal?: AbortSignal): Promise<ProbeConfigList> {
  return (await get<ProbeConfigList>("/api/v2/probes/config", { cluster_id: clusterId }, signal)).data;
}

export async function setProbeConfig(host: string, input: ProbeConfigInput): Promise<ProbeTargetView> {
  return (await put<ProbeTargetView>(`/api/v2/probes/config/${encodeURIComponent(host)}`, input)).data;
}

/** 一个域名的探测曲线与这段时间的说明（window：顶栏选的时段；空 = 后端的默认） */
export async function getProbeSeries(clusterId: string, host: string, window: string, signal?: AbortSignal): Promise<ProbeSeries> {
  const params: Record<string, string> = { cluster_id: clusterId };
  if (window) params.window = window;
  return (await get<ProbeSeries>(`/api/v2/probes/${encodeURIComponent(host)}/series`, params, signal)).data;
}
