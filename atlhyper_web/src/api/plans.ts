/**
 * 方案（A1）：一个具体改动，经人批准后由 AtlHyper 执行并观察，没达标自动改回去。类型由 api/openapi.yaml 生成。
 */
import type { components } from "@/types/api.gen";
import { get, post } from "./request";

export type ActionPlan = components["schemas"]["ActionPlan"];
export type PlanChange = components["schemas"]["PlanChange"];

export async function listPlans(clusterId: string, incidentId: string, signal?: AbortSignal): Promise<ActionPlan[]> {
  return (await get<components["schemas"]["PlanList"]>("/api/v2/plans", { cluster_id: clusterId, incident_id: incidentId }, signal)).data.plans;
}

export async function approvePlan(id: string): Promise<ActionPlan> {
  return (await post<ActionPlan>(`/api/v2/plans/${encodeURIComponent(id)}/approve`, {})).data;
}

export async function keepPlan(id: string): Promise<ActionPlan> {
  return (await post<ActionPlan>(`/api/v2/plans/${encodeURIComponent(id)}/keep`, {})).data;
}
