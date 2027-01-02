/**
 * 方案：一个具体改动，经人批准后由 AtlHyper 执行并观察，没达标自动改回去。类型由 api/openapi.yaml 生成。
 */
import { listField } from "@/lib/unreadable";
import type { components } from "@/types/api.gen";
import { get, post } from "./request";

export type ActionPlan = components["schemas"]["ActionPlan"];
export type PlanChange = components["schemas"]["PlanChange"];

/** 一起事件的方案：plans 没结束的都在、已结束的列最近几份（没列的几份在 finishedOmitted）；leftover 同一对象上一起事件留下、没有自动改回的 */
export type PlanListing = components["schemas"]["PlanList"];

export async function listPlans(clusterId: string, incidentId: string, signal?: AbortSignal): Promise<PlanListing> {
  const { data } = await get<PlanListing>("/api/v2/plans", { cluster_id: clusterId, incident_id: incidentId }, signal);
  return { ...data, plans: listField(data.plans), leftover: listField(data.leftover) };
}

/** 这个集群里待核实、已结束的方案（不论挂没挂事件） */
export async function listUnverifiedPlans(clusterId: string, signal?: AbortSignal): Promise<ActionPlan[]> {
  const { data } = await get<PlanListing>("/api/v2/plans", { cluster_id: clusterId, needs_verification: true }, signal);
  return listField(data.plans);
}

export async function approvePlan(id: string): Promise<ActionPlan> {
  return (await post<ActionPlan>(`/api/v2/plans/${encodeURIComponent(id)}/approve`, {})).data;
}

/** 撤回批准了、指令还没被 Agent 取走的方案；已被取走时 409 plan_command_taken */
export async function withdrawPlan(id: string): Promise<ActionPlan> {
  return (await post<ActionPlan>(`/api/v2/plans/${encodeURIComponent(id)}/withdraw`, {})).data;
}

export async function keepPlan(id: string): Promise<ActionPlan> {
  return (await post<ActionPlan>(`/api/v2/plans/${encodeURIComponent(id)}/keep`, {})).data;
}

export type PlanVerification = components["schemas"]["PlanVerifyRequest"];

/** 有人去集群里核实过了：写下实际生效了没有与看到了什么；现在不用核实时 409 plan_not_to_verify */
export async function verifyPlan(id: string, body: PlanVerification): Promise<ActionPlan> {
  return (await post<ActionPlan>(`/api/v2/plans/${encodeURIComponent(id)}/verify`, body)).data;
}
