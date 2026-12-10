/**
 * 容量（S6）：多久会用完、申请的和实际用的、按建议生成方案。类型由 api/openapi.yaml 生成。
 */
import type { components } from "@/types/api.gen";
import type { ActionPlan } from "./plans";
import { get, post } from "./request";

export type CapacityForecastList = components["schemas"]["CapacityForecastList"];
export type CapacityForecast = components["schemas"]["CapacityForecast"];
export type CapacityForecastDetail = components["schemas"]["CapacityForecastDetail"];
export type CapacityRightsizing = components["schemas"]["CapacityRightsizing"];
export type RightsizingItem = components["schemas"]["RightsizingItem"];
export type ResourceUse = components["schemas"]["ResourceUse"];
export type CapacityWorkload = components["schemas"]["CapacityWorkload"];
export type CapacityParams = components["schemas"]["CapacityParams"];

export async function listCapacityForecasts(clusterId: string, signal?: AbortSignal): Promise<CapacityForecastList> {
  return (await get<CapacityForecastList>("/api/v2/capacity/forecasts", { cluster_id: clusterId }, signal)).data;
}

export async function getCapacityForecast(clusterId: string, key: string, signal?: AbortSignal): Promise<CapacityForecastDetail> {
  return (await get<CapacityForecastDetail>(`/api/v2/capacity/forecasts/${encodeURIComponent(key)}`, { cluster_id: clusterId }, signal)).data;
}

export async function getCapacityRightsizing(clusterId: string, signal?: AbortSignal): Promise<CapacityRightsizing> {
  return (await get<CapacityRightsizing>("/api/v2/capacity/rightsizing", { cluster_id: clusterId }, signal)).data;
}

/** 手动重算一项预测（capacity.refresh）；经 Agent 取数，最多等 45 秒 */
export async function refreshCapacityForecast(clusterId: string, key: string): Promise<CapacityForecastDetail> {
  const path = `/api/v2/capacity/forecasts/${encodeURIComponent(key)}/refresh?cluster_id=${encodeURIComponent(clusterId)}`;
  return (await post<CapacityForecastDetail>(path, undefined, undefined, 45_000)).data;
}

/** 按这个工作负载的建议生成待批准的方案（cluster_id 放查询参数，与其它接口一致） */
export async function proposeCapacityPlan(clusterId: string, w: CapacityWorkload): Promise<ActionPlan> {
  const path = `/api/v2/capacity/rightsizing/${encodeURIComponent(w.namespace)}/${encodeURIComponent(w.kind.toLowerCase())}/${encodeURIComponent(w.name)}/plan?cluster_id=${encodeURIComponent(clusterId)}`;
  return (await post<ActionPlan>(path)).data;
}
