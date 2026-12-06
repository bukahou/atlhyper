/**
 * HPA 与 HTTPRoute 列表（资源页「工作负载」「网络」两类；后端从快照取、已转成列表项，前端直接用）
 */
import { get } from "./request";
import type { components } from "@/types/api.gen";

export type HPAItem = components["schemas"]["K8sHPAItem"];
export type HTTPRouteItem = components["schemas"]["K8sHTTPRouteItem"];

interface ListResponse<T> {
  message: string;
  data: T[];
  total: number;
}

interface ClusterResourceParams {
  cluster_id: string;
  namespace?: string;
}

export function getHPAList(params: ClusterResourceParams, signal?: AbortSignal) {
  return get<ListResponse<HPAItem>>("/api/v2/hpas", params, signal);
}

export function getHTTPRouteList(params: ClusterResourceParams, signal?: AbortSignal) {
  return get<ListResponse<HTTPRouteItem>>("/api/v2/httproutes", params, signal);
}
