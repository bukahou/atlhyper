/**
 * 告警条件（A5）：用户定的线，过线并持续够久就开立事件。类型由 api/openapi.yaml 生成。
 */
import type { components } from "@/types/api.gen";
import { del, get, post, put } from "./request";

export type AlertCondition = components["schemas"]["AlertCondition"];
export type ConditionList = components["schemas"]["ConditionList"];
export type ConditionInput = components["schemas"]["ConditionInput"];
export type ConditionMetric = components["schemas"]["ConditionMetric"];
export type ConditionUnit = components["schemas"]["ConditionUnit"];
export type ConditionTarget = components["schemas"]["ConditionTarget"];

export async function listConditions(clusterId: string, signal?: AbortSignal): Promise<ConditionList> {
  return (await get<ConditionList>("/api/v2/notify/conditions", { cluster_id: clusterId }, signal)).data;
}

export async function createCondition(input: ConditionInput): Promise<AlertCondition> {
  return (await post<AlertCondition>("/api/v2/notify/conditions", input)).data;
}

export async function updateCondition(id: string, input: ConditionInput): Promise<AlertCondition> {
  return (await put<AlertCondition>(`/api/v2/notify/conditions/${encodeURIComponent(id)}`, input)).data;
}

export type ConditionPreview = components["schemas"]["ConditionPreview"];

/** 照这条条件（不保存）回放过去 7 天会触发几次 */
export async function previewCondition(input: ConditionInput): Promise<ConditionPreview> {
  return (await post<ConditionPreview>("/api/v2/notify/conditions/preview", input)).data;
}

export async function deleteCondition(id: string): Promise<void> {
  await del(`/api/v2/notify/conditions/${encodeURIComponent(id)}`);
}
