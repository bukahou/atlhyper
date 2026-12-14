/**
 * HPA、Gateway 与 HTTPRoute 列表（资源页「工作负载」「网络」几类；后端从快照取、已转成列表项，前端直接用）
 */
import { get } from "./request";
import type { components } from "@/types/api.gen";
import type { CollectedList } from "./list-collection";

export type HPAItem = components["schemas"]["K8sHPAItem"];
export type HTTPRouteItem = components["schemas"]["K8sHTTPRouteItem"];
export type GatewayItem = components["schemas"]["K8sGatewayItem"];

type ListResponse<T> = CollectedList<T>;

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

/** Agent 没有读 Gateway 的权限时 collection 是没采到、原因 no_permission */
export function getGatewayList(params: ClusterResourceParams, signal?: AbortSignal) {
  return get<ListResponse<GatewayItem>>("/api/v2/gateways", params, signal);
}
